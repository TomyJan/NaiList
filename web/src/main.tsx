import React from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "./styles.css";
import "./motion.css";
import { SITE_VERSION } from "./runtime";
document.documentElement.dataset.version = SITE_VERSION;
requestAnimationFrame(() => {
  for (const font of document.querySelectorAll<HTMLLinkElement>(
    "link[data-nailist-font]",
  ))
    font.media = "all";
});
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
