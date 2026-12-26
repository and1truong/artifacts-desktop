// Bundles the app's pages into artifacts/frontend/dist (make art-web).
//
// The create form checks the imports of a component with the analyzer the viewer
// uses (tools/tsx-artifact/analyze.ts), which brings sucrase into the bundle.
// One file of sucrase holds, in a string, a method that calls eval: the code that
// its react-hot-loader transform writes into classes. The analyzer never turns
// that transform on, but "make art-web" refuses any bundle with that text in it
// (docs/plan/04-security.md R7). So the string is emptied here, as the file is
// bundled; node_modules stays as it is. Anything but exactly that string in
// exactly that file fails the build: a changed sucrase has to be looked at again.
// Copied from ccviewer/frontend/build.ts.

import { join } from "node:path";
import type { BunPlugin } from "bun";

const DEAD_EVAL = '"__reactstandin__regenerateByEval(key, code) {this[key] = eval(code);}"';

const HOLDER = /[\\/]node_modules[\\/]sucrase[\\/]dist[\\/]esm[\\/]transformers[\\/]RootTransformer\.js$/;

let emptied = 0;
const deadEval: BunPlugin = {
  name: "sucrase-dead-eval",
  setup(build) {
    build.onLoad({ filter: HOLDER }, async ({ path }) => {
      const parts = (await Bun.file(path).text()).split(DEAD_EVAL);
      if (parts.length !== 2) {
        throw new Error(`sucrase's RootTransformer.js holds the react-hot-loader eval string ${parts.length - 1} times, not once`);
      }
      emptied++;
      return { contents: parts.join('""'), loader: "js" };
    });
  },
};

// As "bun build --target browser --production" does it.
await Bun.build({
  entrypoints: [join(import.meta.dir, "src", "main.tsx")],
  outdir: join(import.meta.dir, "dist"),
  target: "browser",
  minify: true,
  define: { "process.env.NODE_ENV": '"production"' },
  jsx: { runtime: "automatic", development: false },
  plugins: [deadEval],
});
if (emptied !== 1) {
  throw new Error(`sucrase's RootTransformer.js was bundled ${emptied} times, not once: see artifacts/frontend/build.ts`);
}
