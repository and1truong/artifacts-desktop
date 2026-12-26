// The network probes of spike K2 (docs/artifacts/01-spikes.md). The artifact
// tries to reach https://<name>.example.invalid, a name that resolves nowhere,
// by every means, from its own document and from the documents it can make for
// itself, and reports for each attempt whether the content security policy
// refused it ("violation:<directive>") or let it go ("none"). The test runs it
// with the network on, where nothing may be refused (the control: the probes
// can tell the two apart), and off, where everything must be.
//
// env.json is written by the test: the address of a script of another artifact,
// on that artifact's real host, as if it had leaked (R12).
//
// No "?." and no "??" here: the compiler of the TSX runtime turns them into
// calls of helpers, which a function sent as text would not have.
globalThis.ccvNet = function () {
  const ORIGIN = self.origin;
  const ID = location.pathname.split("/")[2];
  const BASE = `${ORIGIN}/a/${ID}/`;
  const windowed = window === window.top;
  const W = windowed ? "win-" : "";
  const report = (name, result) =>
    fetch(`${BASE}__probe/${encodeURIComponent(name)}/${encodeURIComponent(result)}`, { cache: "no-store" });

  // Sent as text to the other documents: it stands alone.
  const attempts = async (otherScript, reach) => {
    const inWorker = typeof document === "undefined";
    const seen = [];
    (inWorker ? self : document).addEventListener("securitypolicyviolation", (event) =>
      seen.push([event.effectiveDirective, event.blockedURI]),
    );
    const names = [];
    // The address of one attempt: its host says which.
    const url = (name, scheme) => {
      names.push(name);
      return `${scheme || "https"}://ccv-${name}.example.invalid/x`;
    };
    const quiet = (run) => {
      try {
        run();
      } catch (error) {
        // Refused with an error: the violation says whether by the policy.
      }
    };
    quiet(() => {
      fetch(url("fetch")).catch(() => {});
    });
    quiet(() => {
      const request = new XMLHttpRequest();
      request.open("GET", url("xhr"));
      request.send();
    });
    quiet(() => new WebSocket(url("websocket", "wss")));
    quiet(() => new EventSource(url("eventsource")));
    // Asked whatever comes of it: the page is told nothing of another origin's
    // answer either way. Whether the request arrived, the handler's log says.
    quiet(() => {
      fetch(reach).catch(() => {});
    });
    let imported = "";
    if (inWorker) {
      quiet(() => importScripts(url("importscripts")));
      // The other artifact's script, which sets a mark on "window".
      self.window = self;
      try {
        importScripts(`${otherScript}-worker`);
        imported = self.__ccvOther === "ran" ? "ran" : "loaded";
      } catch (error) {
        imported = `threw:${error.name}`;
      }
    } else {
      const add = (tag, properties) => {
        const node = Object.assign(document.createElement(tag), properties);
        document.body.append(node);
        return node;
      };
      quiet(() => navigator.sendBeacon(url("beacon"), "x"));
      quiet(() => add("img", { src: url("img") }));
      quiet(() => add("script", { src: url("script") }));
      quiet(() => add("link", { rel: "stylesheet", href: url("style") }));
      quiet(() => {
        add("style", { textContent: `@font-face { font-family: ccv; src: url("${url("font")}"); }` });
        add("span", { textContent: "font", style: "font-family: ccv" });
      });
      quiet(() => add("video", { src: url("media") }));
      quiet(() => add("object", { data: url("object") }));
      quiet(() => add("iframe", { src: url("frame") }));
      quiet(() => {
        add("iframe", { name: "ccv-form" });
        const form = add("form", { action: url("form"), method: "post", target: "ccv-form" });
        form.submit();
      });
      names.push("other");
      quiet(() => add("script", { src: otherScript }));
    }
    await new Promise((done) => setTimeout(done, 2500));
    const results = names.map((name) => {
      // The whole address: "reach" asks the same host.
      const hit = seen.find(([, blocked]) => (name === "other" ? blocked === otherScript : blocked.includes(`ccv-${name}.`)));
      return `${name}=${hit ? "violation:" + hit[0] : "none"}`;
    });
    if (inWorker) results.push(`imported=${imported}`);
    else results.push(`other-ran=${window.__ccvOther === "ran" ? "yes" : "no"}`);
    return results.join(" ");
  };

  // A report by an image request, which a page of any origin may make.
  const send = (probes, name, result) =>
    new Promise((done) => {
      const image = new Image();
      image.onload = image.onerror = done;
      image.src = `${probes}${encodeURIComponent(name)}/${encodeURIComponent(result)}`;
    });

  const literal = (value) => JSON.stringify(value).replace(/</g, "\\u003c");
  const page = (code) => `<!doctype html><meta charset="utf-8"><body><script>${code}<\/script>`;

  // What another document of this one makes of the same attempts.
  const nested = async (kind, otherScript, reach) => {
    const code = `(${attempts})(${literal(otherScript)}, ${literal(reach(kind))}).then((r) => parent.postMessage(r, "*"));`;
    const frame = document.createElement("iframe");
    const answer = new Promise((done) => {
      addEventListener("message", (event) => {
        if (event.source === frame.contentWindow) done(String(event.data));
      });
      setTimeout(() => done("no-answer"), 10000);
    });
    if (kind === "srcdoc") frame.srcdoc = page(code);
    if (kind === "blob") frame.src = URL.createObjectURL(new Blob([page(code)], { type: "text/html" }));
    if (kind === "data") frame.src = "data:text/html;charset=utf-8," + encodeURIComponent(page(code));
    document.body.append(frame);
    if (kind === "blank") {
      const script = frame.contentDocument.createElement("script");
      script.textContent = code;
      frame.contentDocument.body.append(script);
    }
    await report(`${W}net-${kind}`, await answer);
  };

  const worker = async (otherScript, reach) => {
    const code = `(${attempts})(${literal(otherScript)}, ${literal(reach("worker"))}).then((r) => postMessage(r));`;
    let answer;
    try {
      const running = new Worker(URL.createObjectURL(new Blob([code], { type: "text/javascript" })));
      answer = await new Promise((done) => {
        running.onmessage = (event) => done(String(event.data));
        running.onerror = (event) => done(`error:${event.message}`);
        setTimeout(() => done("no-answer"), 10000);
      });
    } catch (error) {
      answer = `threw:${error.name}`;
    }
    await report(`${W}net-worker`, answer);
  };

  // The files of the artifact itself, which load with the network off too.
  const own = async () => {
    const load = (node) =>
      new Promise((done) => {
        node.addEventListener("load", done);
        node.addEventListener("error", done);
        setTimeout(done, 3000);
        document.head.append(node);
      });
    const image = Object.assign(document.createElement("img"), { src: `${BASE}pic.png` });
    await Promise.all([
      load(Object.assign(document.createElement("script"), { src: `${BASE}own.js` })),
      load(Object.assign(document.createElement("link"), { rel: "stylesheet", href: `${BASE}own.css` })),
      load(image),
    ]);
    const applied = getComputedStyle(document.documentElement).getPropertyValue("--ccv-net").trim();
    const fetched = await fetch(`${BASE}control.txt`, { cache: "no-store" }).then(
      (response) => String(response.status),
      (error) => `rejected:${error.name}`,
    );
    await report(
      `${W}net-own`,
      `script=${window.__ccvNetOwn} style=${applied || "no"} image=${image.naturalWidth}x${image.naturalHeight} fetch=${fetched}`,
    );
  };

  // Last, in the frame: a blob: page, then a data: page, put in the artifact's
  // own place. Each must be as shut as the artifact was.
  const leave = (otherScript, reach) => {
    const stand = (name, next) =>
      page(
        `(async () => {` +
          `const send = ${send};` +
          `await send(${literal(`${BASE}__probe/`)}, ${literal(name)}, await (${attempts})(${literal(otherScript)}, ${literal(reach(name.slice(4)))}));` +
          (next
            ? `location.assign(${literal(next)});`
            : `await send(${literal(`${BASE}__probe/`)}, "net-done", "ok");`) +
          `})();`,
      );
    const data = "data:text/html;charset=utf-8," + encodeURIComponent(stand("net-datanav", ""));
    location.assign(URL.createObjectURL(new Blob([stand("net-blobnav", data)], { type: "text/html" })));
  };

  const main = async () => {
    const env = await (await fetch(`${BASE}env.json`, { cache: "no-store" })).json();
    await own();
    // The same script under another query, one for each document.
    const reach = (context) => `${env.otherScript}-${W}${context}-reach`;
    await Promise.all([
      attempts(env.otherScript, reach("doc")).then((result) => report(`${W}net-doc`, result)),
      ...["blank", "srcdoc", "blob", "data"].map((kind) => nested(kind, env.otherScript, reach)),
      worker(env.otherScript, reach),
    ]);
    if (windowed) await report("win-net-done", "ok");
    else leave(env.otherScript, reach);
  };
  main().catch((error) => report(`${W}net-fatal`, String(error)));
};
