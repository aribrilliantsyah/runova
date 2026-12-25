import { h } from "/assets/js/dom.js";

export const phoneList = () => matchMedia("(max-width: 760px)");
export const PHONE_PAGE_SIZE = 12;

/** Fetch the next server page near the end of a list, with a button for keyboard access and retry. */
export function mobileFeed(append) {
  const status = h("span", { class: "muted", role: "status" });
  const button = h("button", { class: "btn", type: "button", onclick: () => more() }, "Muat lagi");
  const el = h("div", { class: "mobile-feed", hidden: true }, status, button);
  let fetchPage;
  let generation = 0;
  let next = 0;
  let total = 0;
  let busy = false;
  let ids = new Set();
  const observer = typeof IntersectionObserver === "function" ? new IntersectionObserver(entries => {
    if (entries.some(entry => entry.isIntersecting)) void more();
  }, { rootMargin: "100px 0px" }) : null;

  function watch() {
    observer?.disconnect();
    el.hidden = next >= total;
    if (!el.hidden) observer?.observe(el);
  }
  function reset(page, fetch) {
    generation++;
    fetchPage = fetch;
    next = page ? page.offset + page.limit : 0;
    total = page?.total ?? 0;
    ids = new Set(page?.items.map(item => item.id));
    button.disabled = busy = false;
    status.textContent = "";
    watch();
  }
  async function more() {
    if (busy || el.hidden || !el.isConnected) return;
    const current = generation;
    busy = button.disabled = true;
    observer?.disconnect();
    status.textContent = "Memuat…";
    try {
      const page = await fetchPage(next);
      if (generation !== current || !el.isConnected) return;
      const items = page.items.filter(item => {
        if (ids.has(item.id)) return false;
        ids.add(item.id);
        return true;
      });
      append(items);
      next = page.offset + page.limit;
      total = page.items.length ? page.total : next;
      status.textContent = items.length ? `${items.length} ditambahkan` : "";
      watch();
    } catch {
      if (generation === current) status.textContent = "Gagal memuat. Coba lagi.";
    } finally {
      if (generation === current) busy = button.disabled = false;
    }
  }
  return { el, reset, get loading() { return busy; } };
}
