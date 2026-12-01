import * as React from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { ErrorBoundary } from "./components/ErrorBoundary";
import "./styles/app.css";

const root = document.getElementById("root");
if (root === null) {
  throw new Error("web: missing #root");
}
// The outermost boundary: even a crash in the shell shows the error card with
// a Reload button instead of a blank page.
createRoot(root).render(React.createElement(ErrorBoundary, { label: "Konsolai web" }, React.createElement(App)));
