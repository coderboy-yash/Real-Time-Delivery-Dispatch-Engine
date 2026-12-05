import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "../index.css";
import { OpsPage } from "./OpsPage";

// The hosted live ops map: ops.html?accent=e0261b#ot_<token>
// The token is in the URL fragment, so it is never sent to any server in
// requests or Referer headers — only this page's script reads it.
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <OpsPage />
  </StrictMode>,
);
