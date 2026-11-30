import * as React from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import "./styles/app.css";

const root = document.getElementById("root");
if (root === null) {
  throw new Error("web: missing #root");
}
createRoot(root).render(React.createElement(App));
