// Session-attach installation (add-device-pairing task 4.3): this import
// MUST stay first — the module wraps window.fetch/window.WebSocket at
// evaluation time, ahead of the app tree, so the runtime's /wails/* calls
// (and its optional /wails/custom.js load) already pass through the
// session-token wrappers when they start. Token-less (desktop) runs are an
// exact passthrough.
import "./lib/deviceSession";

import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import "./styles.css";

// SAFETY: index.html ships a <div id="root"> and the script is
// module-deferred, so the element exists before this runs.
ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>
);
