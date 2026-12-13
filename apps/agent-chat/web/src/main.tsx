/*! d648af802c19e74fda7680555f20af8b */
import React from "react";
import ReactDOM from "react-dom/client";
import "katex/dist/katex.min.css";
import "./styles/theme.css";
import { App } from "./App";
import { connectDesktop } from "./api/client";
import "./styles/workspace.css";

const rootEl = document.getElementById("root");
if (rootEl) {
  void connectDesktop().then(() => {
    ReactDOM.createRoot(rootEl).render(
      <React.StrictMode>
        <App />
      </React.StrictMode>,
    );
  });
}
