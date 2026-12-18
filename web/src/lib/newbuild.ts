// The service worker kept a new build (sw.ts): load it now, or once the
// page is hidden if a field is in use, so no typing is lost. Called from
// main.ts as the script starts: the worker can tell the page before the app
// has mounted, and the browser holds a worker's messages only until the
// page has loaded, so a listener added later can miss one.
import { usage } from "./usage";

export function watchNewBuild() {
  let pending = false;
  const typing = () => document.activeElement instanceof HTMLInputElement || document.activeElement instanceof HTMLTextAreaElement;
  navigator.serviceWorker.addEventListener("message", (e: MessageEvent) => {
    if ((e.data as { type?: string } | null)?.type !== "new-build") return;
    usage.record("new_build", { typing: typing() });
    if (typing()) pending = true;
    else {
      usage.leave();
      location.reload();
    }
  });
  document.addEventListener("visibilitychange", () => {
    if (pending && document.visibilityState === "hidden") location.reload();
  });
}
