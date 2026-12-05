import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@fontsource/rubik/400.css";
import "@fontsource/rubik/500.css";
import "@fontsource/rubik/700.css";
import "@fontsource/rubik/800.css";
import "./index.css";
import { App } from "./App";
import { loadTrackingWidget } from "./lib/dispatch";

loadTrackingWidget();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
