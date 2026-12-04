import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "../index.css";
import { TrackingPage } from "./TrackingPage";

// The hosted tracking page: track.html?accent=0f766e#tt_<token>
// The token is in the URL fragment, so it is never sent to any server in
// requests or Referer headers — only this page's script reads it.
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <TrackingPage />
  </StrictMode>,
);
