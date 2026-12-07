// Posts what content.js read to the app. The page itself can't: an https page may not fetch
// http://127.0.0.1 (mixed content), and the app's API answers no other origin. APP_URL and
// APP_TOKEN come from config.js, which the app writes into this add-on at every start of the
// browser; the token is what lets this one request through the app's login.
browser.runtime.onMessage.addListener((page) => {
  fetch(APP_URL + "/api/v1/browser/pages", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Nyaanchiver-Addon": APP_TOKEN },
    body: JSON.stringify(page),
  }).catch(() => {});
});
