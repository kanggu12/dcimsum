import { QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App, loadPage } from "./App";
import { queryClient } from "./api/queries";
import { ToastProvider } from "./components/Layer";
import "./styles/app.css";
import { at, inside, isUnder } from "./lib/base";

// Opened without the path it is served under, as at the server's own address behind a proxy: the
// page is there with the path in front.
if (!isUnder(window.location.pathname)) window.location.replace(at(window.location.pathname) + window.location.search + window.location.hash);
loadPage(inside(window.location.pathname));
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ToastProvider>
        <App />
      </ToastProvider>
    </QueryClientProvider>
  </StrictMode>,
);
