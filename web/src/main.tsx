import { QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App, loadPage } from "./App";
import { browserLocale, loadWords } from "./i18n";
import { queryClient } from "./api/queries";
import { ToastProvider } from "./components/Layer";
import "./styles/app.css";
import { at, inside, isUnder } from "./lib/base";
import { watchLost } from "./lib/lost";
import { watchMotion } from "./lib/motion";

watchLost();
watchMotion();
// Opened without the path it is served under, as at the server's own address behind a proxy: the
// page is there with the path in front.
if (!isUnder(window.location.pathname)) window.location.replace(at(window.location.pathname) + window.location.search + window.location.hash);
void loadPage(inside(window.location.pathname));
void loadWords(browserLocale()).catch(() => {});
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ToastProvider>
        <App />
      </ToastProvider>
    </QueryClientProvider>
  </StrictMode>,
);
