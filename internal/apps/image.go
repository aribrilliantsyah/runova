package apps

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"runova/internal/artifact"
	"runova/internal/docker"
	"runova/internal/folders"
	"runova/internal/imageref"
	"runova/internal/store"
)

const (
	imageDefaultPort = 8080
	imagePlatform    = "linux/amd64"
	imagePullTimeout = 10 * time.Minute
	// keepImages is how many deployments per app keep their image on the server.
	keepImages = 3
)

// imageEnvSkip are variables every image carries that are no app setting.
var imageEnvSkip = []string{"PATH", "HOME", "HOSTNAME", "TERM"}

// imageReport builds the review of a pulled image: port, env, required
// folders, what will run and a warning when the image expects root.
func imageReport(ref imageref.Ref, digest string, cfg docker.ImageConfig) artifact.Report {
	r := artifact.Report{
		Kind: artifact.KindImage, Size: cfg.Size, Port: imageDefaultPort, PortSource: "bawaan",
		Language: "docker", ImageRef: ref.String(), Digest: digest, ImageUser: cfg.User, WorkingDir: cfg.WorkingDir,
		Entrypoint: cfg.Entrypoint, Cmd: cfg.Cmd,
		Env: []artifact.EnvVar{}, Folders: []artifact.DetectedFolder{}, Problems: []string{}, Warnings: []string{},
	}
	for _, p := range cfg.ExposedPorts {
		num, proto, _ := strings.Cut(p, "/")
		n, err := strconv.Atoi(num)
		if err != nil || n < 1 || n > 65535 || (proto != "" && proto != "tcp") {
			continue
		}
		if r.PortSource == "bawaan" || n < r.Port {
			r.Port, r.PortSource = n, artifact.SourceImage
		}
	}
	for _, kv := range cfg.Env {
		name, val, _ := strings.Cut(kv, "=")
		if !artifact.ValidEnvName(name) || slices.Contains(imageEnvSkip, name) {
			continue
		}
		secret := artifact.SecretName(name)
		if secret {
			val = ""
		}
		r.Env = append(r.Env, artifact.EnvVar{Name: name, Default: val, Secret: secret, Source: artifact.SourceImage})
	}
	slices.SortFunc(r.Env, func(a, b artifact.EnvVar) int { return strings.Compare(a.Name, b.Name) })
	for _, v := range cfg.Volumes {
		// Only /data itself is bound already. Docker adds an anonymous volume
		// for every other VOLUME path without a mount at that exact path, also
		// under /data, so those become saved folders too.
		if v == folders.DataMount {
			continue
		}
		f, err := folders.Parse(v)
		if err != nil {
			r.Problems = append(r.Problems, fmt.Sprintf("VOLUME image %s tidak bisa disimpan: %s", v, err))
			continue
		}
		r.Folders = append(r.Folders, artifact.DetectedFolder{Folder: f, Source: artifact.SourceImage, Key: "VOLUME", Required: true})
	}
	if u := strings.TrimSpace(cfg.User); u == "" || u == "root" || u == "0" || strings.HasPrefix(u, "root:") || strings.HasPrefix(u, "0:") {
		r.Warnings = append(r.Warnings, "Image ini disiapkan untuk berjalan sebagai root. Runova menjalankannya sebagai user biasa; bila gagal, isi perintah start atau folder tersimpan.")
	}
	return r
}

// SplitCommand splits a start command or program arguments into words: spaces separate, single or
// double quotes group, nothing is expanded.
func SplitCommand(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	in := false
	for _, c := range s {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == ' ' || c == '\t':
			if in {
				out, in = append(out, cur.String()), false
				cur.Reset()
			}
		default:
			cur.WriteRune(c)
			in = true
		}
	}
	if quote != 0 {
		return nil, errors.New("Ada tanda kutip yang tidak tertutup di parameter atau perintah start")
	}
	if in {
		out = append(out, cur.String())
	}
	return out, nil
}

// requireImageFolders holds image apps to absolute folder paths (a relative
// one would be read against the image's WorkingDir, not /data) and to the
// folders the image cannot run without. Other kinds are not checked.
func requireImageFolders(kind artifact.Kind, report artifact.Report, list []folders.Folder, raw []string) error {
	if kind != artifact.KindImage {
		return nil
	}
	for _, p := range raw {
		if !strings.HasPrefix(strings.TrimSpace(p), "/") {
			return errors.New("App image: tulis path absolut, misalnya /app/data atau /data/storage")
		}
	}
	for _, need := range report.Folders {
		if need.Required && !slices.ContainsFunc(list, func(f folders.Folder) bool { return f.Path == need.Path }) {
			return fmt.Errorf("Folder %s wajib disimpan karena image ini menandainya sebagai VOLUME", need.Path)
		}
	}
	return nil
}

func checkImageRuntime(settings store.Settings) error {
	if !settings.Runtimes["image"] {
		return forbidden("Deploy image belum dinyalakan admin")
	}
	return nil
}

func checkImageAllowlist(settings store.Settings, ref imageref.Ref) error {
	if imageref.Match(settings.ImagesAllowlist, ref) {
		return nil
	}
	allowed := "belum ada"
	if len(settings.ImagesAllowlist) > 0 {
		allowed = strings.Join(settings.ImagesAllowlist, ", ")
	}
	return invalid("Image ini tidak diizinkan di server ini. Yang diizinkan: %s", allowed)
}

// checkImageAllowed is the runtime and allowlist check every image deploy,
// new version, redeploy and rollback repeats: the admin can withdraw either
// after the app was created.
func checkImageAllowed(settings store.Settings, rawRef string) error {
	if err := checkImageRuntime(settings); err != nil {
		return err
	}
	ref, err := imageref.Parse(rawRef)
	if err != nil {
		return invalid("%s", err.Error())
	}
	return checkImageAllowlist(settings, ref)
}

// parseStartCmd turns the one line the user typed into argv: an image app's
// start command (empty means the image's own) or another app's arguments.
func parseStartCmd(raw string) ([]string, error) {
	cmd, err := SplitCommand(raw)
	if err != nil {
		return nil, invalid("%s", err.Error())
	}
	return cmd, nil
}

// registryAuth is the login for host: the user's credential credID, which must
// be for that very host so a token never goes to another registry. No
// credential means anonymous.
func (s *Service) registryAuth(ctx context.Context, userID int64, credID *int64, host string) (docker.RegistryAuth, error) {
	if credID == nil {
		return docker.RegistryAuth{}, nil
	}
	c, err := s.Store.RegistryCredential(ctx, *credID, userID)
	if errors.Is(err, store.ErrNotFound) {
		return docker.RegistryAuth{}, invalid("Kredensial registry tidak ditemukan")
	}
	if err != nil {
		return docker.RegistryAuth{}, err
	}
	if c.Host != host {
		return docker.RegistryAuth{}, invalid("Kredensial ini untuk %s, bukan %s", c.Host, host)
	}
	token, err := s.Box.Open(c.TokenEnc)
	if err != nil {
		return docker.RegistryAuth{}, errors.New("decrypt registry credential")
	}
	return docker.RegistryAuth{Username: c.Username, Password: string(token), ServerAddress: c.Host}, nil
}

// imageFetchError turns what the engine said about a registry call into a
// message for the user. The text of err is never passed on as it is: it can
// carry the login (an error that echoes the request), so what is left is a
// fixed message or err with the login scrubbed out.
func imageFetchError(parent, ctx context.Context, err error, auth docker.RegistryAuth, maxMB int, timeout time.Duration) error {
	var de *docker.Error
	switch {
	case parent.Err() != nil:
		return parent.Err()
	case errors.Is(err, docker.ErrImageTooLarge):
		return overQuota("Image melebihi batas %d MB", maxMB)
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil:
		return invalid("Memeriksa image melewati batas waktu %d menit", int(timeout.Minutes()))
	}
	msg := err.Error()
	if auth.Password != "" {
		msg = strings.ReplaceAll(msg, auth.Password, "***")
	}
	if h := auth.Header(); h != "" {
		msg = strings.ReplaceAll(msg, h, "***")
	}
	low := strings.ToLower(msg)
	if strings.Contains(low, "no match for platform") || strings.Contains(low, "specified platform") {
		return invalid("Image ini tidak tersedia untuk %s", imagePlatform)
	}
	if errors.Is(err, docker.ErrNotFound) || (errors.As(err, &de) && (de.Status == 401 || de.Status == 403)) ||
		strings.Contains(low, "unauthorized") || strings.Contains(low, "no basic auth credentials") || strings.Contains(low, "denied") || strings.Contains(low, "not found") {
		return invalid("Image tidak ditemukan atau butuh login registry")
	}
	slog.Warn("image registry call failed", "err", msg)
	return errors.New("image registry call failed: " + msg)
}

// InspectImage checks an image the user named, pulls it by digest and stores
// the review as a waiting upload without a file. Nothing is stored until the
// pull and the inspect both worked, so a failed, cancelled or timed-out check
// leaves the user's earlier image upload alone; only then the earlier one is
// replaced and its image removed when nothing else uses it.
func (s *Service) InspectImage(ctx context.Context, user store.User, raw string, credID *int64, progress func(done, total int64)) (store.Upload, error) {
	settings, err := s.Store.Settings(ctx)
	if err != nil {
		return store.Upload{}, err
	}
	if err := checkImageRuntime(settings); err != nil {
		return store.Upload{}, err
	}
	ref, err := imageref.Parse(raw)
	if err != nil {
		return store.Upload{}, invalid("%s", err.Error())
	}
	if err := checkImageAllowlist(settings, ref); err != nil {
		return store.Upload{}, err
	}
	auth, err := s.registryAuth(ctx, user.ID, credID, ref.Registry)
	if err != nil {
		return store.Upload{}, err
	}
	// The upload limit counts image uploads too. The new one replaces the
	// user's earlier image uploads, so those do not count against it.
	pending, err := s.Store.CountUploads(ctx, user.ID)
	if err != nil {
		return store.Upload{}, err
	}
	earlier, err := s.Store.ImageUploads(ctx, user.ID)
	if err != nil {
		return store.Upload{}, err
	}
	if pending-len(earlier) >= settings.MaxPendingUploads {
		return store.Upload{}, overQuota("Hapus unggahan lama dulu (maksimal %d)", settings.MaxPendingUploads)
	}

	timeout := cmp.Or(s.ImagePullTimeout, imagePullTimeout)
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fail := func(err error) (store.Upload, error) {
		return store.Upload{}, imageFetchError(ctx, pctx, err, auth, settings.ImageMaxMB, timeout)
	}

	info, err := s.Engine.Distribution(pctx, ref.String(), auth)
	if err != nil {
		return fail(err)
	}
	if info.Digest == "" {
		return store.Upload{}, invalid("Registry tidak mengembalikan digest untuk image ini")
	}
	// The engine names no platform for a plain OCI manifest (one that is not an
	// index), so an empty list means unknown: the pulled image tells below.
	want := docker.Platform{OS: "linux", Architecture: "amd64"}
	if len(info.Platforms) > 0 && !slices.Contains(info.Platforms, want) {
		var have []string
		for _, p := range info.Platforms {
			have = append(have, p.OS+"/"+p.Architecture)
		}
		return store.Upload{}, invalid("Image ini tidak tersedia untuk %s. Tersedia: %s", imagePlatform, strings.Join(have, ", "))
	}

	pinned := ref.Pinned(info.Digest)
	if err := s.Engine.PullImageWith(pctx, pinned, docker.PullOptions{
		Auth: auth, Platform: imagePlatform, MaxBytes: int64(settings.ImageMaxMB) << 20, Progress: progress,
	}); err != nil {
		return fail(err)
	}
	cfg, err := s.Engine.InspectImage(pctx, pinned)
	if err != nil {
		s.dropImage(ctx, pinned)
		return fail(err)
	}
	if len(info.Platforms) == 0 && cfg.Platform != want {
		s.dropImage(ctx, pinned)
		return store.Upload{}, invalid("Image ini tidak tersedia untuk %s. Tersedia: %s/%s", imagePlatform, cfg.OS, cfg.Architecture)
	}

	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return store.Upload{}, err
	}
	up := store.Upload{ID: hex.EncodeToString(buf), UserID: user.ID, Report: imageReport(ref, info.Digest, cfg), CreatedAt: s.now().UnixMilli()}
	older, err := s.Store.ImageUploads(ctx, user.ID)
	if err == nil {
		err = s.Store.CreateUpload(ctx, up)
	}
	if err != nil {
		s.dropImage(ctx, pinned)
		return store.Upload{}, err
	}
	for _, o := range older {
		if err := s.Store.DeleteUpload(ctx, o.ID); err != nil {
			slog.Warn("replace image upload", "upload", o.ID, "err", err)
			continue
		}
		s.dropImage(ctx, UploadImage(o))
	}
	return up, nil
}

// pinnedImage is the repo@digest a deployment or upload runs; empty for a
// record without an image.
func pinnedImage(ref, digest string) string {
	r, err := imageref.Parse(ref)
	if err != nil || digest == "" {
		return ""
	}
	return r.Pinned(digest)
}

// UploadImage is the repo@digest of an image upload; empty for other uploads.
func UploadImage(up store.Upload) string {
	if up.Report.Kind != artifact.KindImage {
		return ""
	}
	return pinnedImage(up.Report.ImageRef, up.Report.Digest)
}

// RemoveUnusedImages removes the candidate images (repo@digest) that no kept
// deployment of any app, no app's current deployment and no waiting upload
// uses. Call it after the row that used the image is gone. Failure is only
// logged: the image is disk, not state, and Docker refuses to remove one a
// container still uses.
func (s *Service) RemoveUnusedImages(ctx context.Context, candidates []string) {
	if len(candidates) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	inUse, err := s.Store.ImageRefsInUse(ctx, keepImages)
	if err != nil {
		slog.Warn("check images in use", "err", err)
		return
	}
	done := map[string]bool{}
	for _, pinned := range candidates {
		if pinned == "" || inUse[pinned] || done[pinned] {
			continue
		}
		done[pinned] = true
		if err := s.Engine.RemoveImage(ctx, pinned); err != nil && !errors.Is(err, docker.ErrNotFound) {
			slog.Debug("remove image", "image", pinned, "err", err)
		}
	}
}

func (s *Service) dropImage(ctx context.Context, pinned string) {
	s.RemoveUnusedImages(ctx, []string{pinned})
}
