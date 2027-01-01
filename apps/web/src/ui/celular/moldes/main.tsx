// Entrada da página de conferência dos moldes (moldes-celular.html): os mesmos estilos e fontes do app, um roteador
// próprio por hash (o «voltar» e o aviso de dados não salvos precisam de um) e as cenas.
import "@fontsource/ibm-plex-sans/latin-400.css";
import "@fontsource/ibm-plex-sans/latin-500.css";
import "@fontsource/ibm-plex-sans/latin-600.css";
import "../../../styles.css";
import "../../../app.css";
import "../../../mobile.css";

import { createHashHistory, createRootRoute, createRoute, createRouter, RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { iniciarModoUI } from "../../../shell/modo-ui";
import { observeLayerHistory } from "../../layers";
import { ToastProvider } from "../../ui";
import { iniciarViewportFormulario } from "../../viewport-formulario";
import { Cena, Indice } from "./cenas";

iniciarModoUI();
iniciarViewportFormulario();

const raiz = createRootRoute();
const indice = createRoute({ getParentRoute: () => raiz, path: "/", component: Indice });
const cena = createRoute({
  getParentRoute: () => raiz,
  path: "/$cena",
  // o que a cena guarda no endereço (filtro) ou recebe do teste (fotos, lista local)
  validateSearch: (s: Record<string, unknown>): Record<string, unknown> => s,
  component: function Rota() {
    return <Cena nome={cena.useParams().cena} />;
  },
});
const router = createRouter({ routeTree: raiz.addChildren([indice, cena]), history: createHashHistory() });
observeLayerHistory(router.history);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ToastProvider>
      <RouterProvider router={router} />
    </ToastProvider>
  </StrictMode>,
);
