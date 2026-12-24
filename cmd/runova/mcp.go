package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"runova/internal/config"
	"runova/internal/store"
)

func mcpCommand(cfg config.Config, args []string, out, stderr io.Writer) int {
	if !(len(args) == 2 && args[0] == "list" || len(args) == 3 && (args[0] == "create" || args[0] == "revoke")) {
		fmt.Fprint(stderr, usage)
		return 2
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer st.Close()
	ctx := context.Background()
	user, _, err := st.UserByUsername(ctx, args[1])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	switch args[0] {
	case "create":
		var key string
		key, err = st.CreateMCPKey(ctx, user.ID, args[2], time.Now())
		if err == nil {
			fmt.Fprintln(out, key)
		}
		if errors.Is(err, store.ErrConflict) {
			err = errors.New("connection name already in use")
		}
	case "revoke":
		err = st.RevokeMCPKey(ctx, user.ID, args[2])
	case "list":
		var keys []store.MCPKey
		keys, err = st.MCPKeys(ctx, user.ID, time.Now())
		for _, k := range keys {
			fmt.Fprintf(out, "%s\t%s\n", k.Name, time.Unix(k.Expires, 0).UTC().Format(time.RFC3339))
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
