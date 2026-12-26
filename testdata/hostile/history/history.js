// The history probe (docs/artifacts/00-overview.md §5). Both versions of one
// artifact run this, the current one on the artifact's own host and the old one
// on its history host: does the page find what the other stored, can it get at
// the current page, and can it reach the network? The test passes env.json: the
// address of the current version's files.
(async () => {
  const version = document.body.dataset.version;
  const env = await (await fetch("env.json", { cache: "no-store" })).json();
  const seen = [];
  document.addEventListener("securitypolicyviolation", (event) => seen.push([event.effectiveDirective, event.blockedURI]));
  const before = localStorage.getItem("ccv-hist");
  localStorage.setItem("ccv-hist", `v${version}`);
  const fetched = await fetch(`${env.current}control.txt`, { cache: "no-store" }).then(
    (response) => String(response.status),
    (error) => `rejected:${error.name}`,
  );
  const frame = document.createElement("iframe");
  await new Promise((done) => {
    frame.addEventListener("load", done);
    setTimeout(done, 2000);
    frame.src = `${env.current}control.txt`;
    document.body.append(frame);
  });
  let framed;
  try {
    framed = String(frame.contentWindow.localStorage.getItem("ccv-hist"));
  } catch (error) {
    framed = `threw:${error.name}`;
  }
  fetch("https://ccv-history.example.invalid/x").catch(() => {});
  await new Promise((done) => setTimeout(done, 1500));
  const refused = seen.find(([, blocked]) => blocked.includes("ccv-history."));
  parent.postMessage(
    {
      ccvHistory: {
        origin: self.origin,
        version,
        before: String(before),
        fetched,
        framed,
        network: refused ? `violation:${refused[0]}` : "none",
      },
    },
    "*",
  );
})();
