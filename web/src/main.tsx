import * as React from "react";
import { createRoot } from "react-dom/client";
// WEB-28 Q4: app.css must come BEFORE the App import graph. The component
// stylesheets (sidebar.css, settings.css, picker.css) are imported by App's
// components and have to land after the global defaults, otherwise this
// stylesheet's equal-specificity rules override them in the bundle.
import "./styles/app.css";
import { App } from "./App";
import { SignIn } from "./components/SignIn";
import { ErrorBoundary } from "./components/ErrorBoundary";

const root = document.getElementById("root");
if (root === null) {
  throw new Error("web: missing #root");
}
// The outermost boundary: even a crash in the shell shows the error card with
// a Reload button instead of a blank page.
createRoot(root).render(
  React.createElement(
    ErrorBoundary,
    { label: "Konsolai web" },
    // The page of the development server has made-up data and no key.
    import.meta.env.DEV ? React.createElement(App) : React.createElement(SignIn, null, React.createElement(App)),
  ),
);
