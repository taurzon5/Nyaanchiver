// Reads the page's title and every link, plus the release rows of a Nyaa listing or torrent page,
// and hands them to background.js. A magnet link clicked here goes to the app instead of a torrent
// program this browser doesn't have.
(() => {
  const MAX_LINKS = 3000;
  const MAX_SENDS = 10;
  let sends = 0;
  let lastKey = "";

  const clean = (s) => (s || "").replace(/\s+/g, " ").trim().slice(0, 500);
  const textOf = (el) => (el ? clean(el.textContent || el.title || el.getAttribute("aria-label")) : "");
  const isNyaa = /(^|\.)nyaa\.(si|land)$/.test(location.hostname) || /(^|\.)sukebei\.nyaa\.si$/.test(location.hostname);

  function nyaaListing() {
    const rows = [];
    for (const tr of document.querySelectorAll("table.torrent-list tbody tr")) {
      const td = tr.querySelectorAll("td");
      if (td.length < 7) continue;
      const nameLink = [...td[1].querySelectorAll('a[href^="/view/"]')].filter((a) => !a.classList.contains("comments")).pop();
      if (!nameLink) continue;
      rows.push({
        name: clean(nameLink.title || nameLink.textContent),
        view: nameLink.href,
        magnet: (tr.querySelector('a[href^="magnet:"]') || {}).href || "",
        torrent: (tr.querySelector('a[href$=".torrent"]') || {}).href || "",
        size: textOf(td[3]),
        date: td[4].getAttribute("data-timestamp") || "",
        seeders: parseInt(textOf(td[5]), 10) || 0,
        leechers: parseInt(textOf(td[6]), 10) || 0,
        category: clean((td[0].querySelector("a") || {}).title),
      });
    }
    return rows;
  }

  function nyaaTorrentPage() {
    if (!/^\/view\/\d+/.test(location.pathname)) return [];
    const title = document.querySelector(".panel-heading .panel-title");
    const magnet = document.querySelector('a[href^="magnet:"]');
    if (!title || !magnet) return [];
    const field = (label) => {
      for (const cell of document.querySelectorAll(".panel-body .row > div")) {
        if (clean(cell.textContent) === label) return textOf(cell.nextElementSibling);
      }
      return "";
    };
    return [{
      name: textOf(title),
      view: location.origin + location.pathname,
      magnet: magnet.href,
      torrent: (document.querySelector('a[href$=".torrent"]') || {}).href || "",
      size: field("File size:"),
      date: (document.querySelector("[data-timestamp]") || { getAttribute: () => "" }).getAttribute("data-timestamp") || "",
      seeders: parseInt(field("Seeders:"), 10) || 0,
      leechers: parseInt(field("Leechers:"), 10) || 0,
      category: field("Category:"),
    }];
  }

  function read() {
    const links = [];
    const seen = new Set();
    for (const a of document.querySelectorAll("a[href]")) {
      const href = a.href;
      if (!href || href.startsWith("javascript:") || seen.has(href)) continue;
      seen.add(href);
      links.push({ href, text: textOf(a) });
      if (links.length >= MAX_LINKS) break;
    }
    const releases = isNyaa ? [...nyaaListing(), ...nyaaTorrentPage()] : [];
    return { url: location.href, title: clean(document.title), links, releases };
  }

  function send(extra) {
    const page = Object.assign(read(), extra || {});
    const key = page.url + "|" + page.links.length + "|" + page.releases.length;
    if (!extra && (key === lastKey || sends >= MAX_SENDS)) return;
    lastKey = key;
    sends++;
    browser.runtime.sendMessage(page);
  }

  send();

  // Pages that fill themselves in later (infinite scroll, search as you type) are read again a
  // moment after they settle, a few times at most.
  let timer = 0;
  new MutationObserver(() => {
    clearTimeout(timer);
    timer = setTimeout(() => send(), 2000);
  }).observe(document.body || document.documentElement, { childList: true, subtree: true });

  document.addEventListener("click", (e) => {
    const a = e.target instanceof Element ? e.target.closest('a[href^="magnet:"]') : null;
    if (!a) return;
    e.preventDefault();
    const row = a.closest("tr");
    send({ clicked: { href: a.href, text: textOf(a), context: row ? textOf(row) : "" } });
  }, true);
})();
