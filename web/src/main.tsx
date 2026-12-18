import { QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App, loadPage } from "./App";
import { queryClient } from "./api/queries";
import { reloadWhenUpgraded } from "./components/Broken";
import { ToastProvider } from "./components/Layer";
import "./styles/app.css";

reloadWhenUpgraded();
loadPage(window.location.pathname);
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ToastProvider>
        <App />
      </ToastProvider>
    </QueryClientProvider>
  </StrictMode>,
);
