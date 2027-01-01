import "@fontsource/ibm-plex-sans/latin-400.css";
import "@fontsource/ibm-plex-sans/latin-500.css";
import "@fontsource/ibm-plex-sans/latin-600.css";
import "@fontsource/ibm-plex-mono/latin-400.css";
import "./styles.css";
import "./app.css";
import "./mobile.css";

import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ligarLojaDaTela, pedidoLoja } from "./lib/loja-da-tela";
import { agendarObservabilidade, capturarErroReact } from "./lib/observabilidade/iniciar";
import { qc } from "./lib/query-client";
import { onSessionChange, session } from "./lib/session";
import { useArmazem } from "./lib/store-externo";
import { carregarTelas, router } from "./router";
import { iniciarViewportFormulario } from "./ui/viewport-formulario";
import EscolhaLoja from "./shell/EscolhaLoja";
import { iniciarModoUI } from "./shell/modo-ui";
import { ToastProvider } from "./ui/ui";

import { DocumentoSheet } from "./ui/DocumentoSheet";

iniciarModoUI();
// Modo vendedor instalável (LX-00a): registra o service worker (escopo /campo) já na abertura, antes da tela do campo carregar
// «/configurar» também: a tela «No seu bolso» (ONB-03) oferece «Instalar agora», e o convite do navegador só vem no começo da carga
if (/^\/(campo|configurar)/.test(window.location.pathname)) void import("./lib/offline/pwa").then((m) => m.iniciarPwa());
iniciarViewportFormulario();

// M-16: no celular fraco a cadeia «JS → renovar sessão → chunk da tela → dados» é o que pesa. Os chunks da tela inicial e da
// gaveta começam a baixar assim que há sessão (o import() é o mesmo da rota: nada baixa duas vezes). Visitante e tela de login
// não baixam nada disso. Sem Economia de dados, depois que a tela inicial assentou e com o navegador ocioso, baixa também
// os chunks das telas mais usadas.
const conexao = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection;
let aquecido = false;
const aquecer = () => {
  if (aquecido || !session.token) return;
  aquecido = true;
  void carregarTelas().then((m) => m.telas.PainelPainel());
  // tablet: a gaveta; celular: a casca dele (CEL-01). O computador não baixa nenhuma das duas.
  const ui = document.documentElement.dataset.ui;
  if (ui === "tablet") void import("./shell/Gaveta");
  if (ui === "celular") void import("./shell/celular/CascaCelular");
  if (conexao?.saveData) return;
  const ocioso: (fn: () => void) => void = (fn) => ("requestIdleCallback" in window ? requestIdleCallback(fn, { timeout: 8000 }) : setTimeout(fn, 3000));
  setTimeout(() => ocioso(async () => {
    const telas = await carregarTelas().then((m) => m.telas, () => undefined); // melhor-esforço, como cada tela abaixo
    if (!telas) return;
    for (const carrega of [telas.VendasLista, telas.ItensItensLista, telas.FinanceiroLancamentos, telas.VendasForm]) {
      await carrega().catch(() => undefined); // melhor-esforço: pré-carga de telas no ocioso; quem abrir a tela baixa o pedaço e a falha aparece ali
      await new Promise((r) => setTimeout(r, 400));
    }
  }), 1500);
};
// a primeira navegação resolvida com sessão (o app só resolve assim depois de `session.restore()`) dispara o aquecimento
router.subscribe("onResolved", aquecer);

// TROCA-LOJA-63: cada tela é da loja que o topo mostrava quando a pessoa chegou nela
ligarLojaDaTela(qc, (fn) => router.subscribe("onBeforeNavigate", (e) => { if (e.pathChanged) fn(); }), () => session.token);
/** A janela da troca de loja vale em qualquer tela (casca, Modo vendedor, assistente): mora ao lado do roteador. */
function PerguntaDeLoja() {
  const pedido = useArmazem(pedidoLoja);
  return pedido ? <EscolhaLoja pedido={pedido} /> : null;
}

// Sessão expirada em qualquer lugar → volta para o login.
onSessionChange(() => router.invalidate());

createRoot(document.getElementById("root")!, { onCaughtError: capturarErroReact }).render(
  <StrictMode>
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <RouterProvider router={router} />
        <DocumentoSheet />
        <PerguntaDeLoja />
      </ToastProvider>
    </QueryClientProvider>
  </StrictMode>,
);

// A marca de primeira pintura das telas de entrada (index.html) sai quando a primeira tela monta: daí em diante o CSS vê o `.auth`, e qualquer
// outra (a casca, a tela de erro) já sai no tema da pessoa. O `onResolved` do roteador chega antes da tela e piscava claro. `.toasts` não é tela.
const raiz = document.getElementById("root")!;
new MutationObserver((_, vigia) => {
  if (!raiz.querySelector(":scope > :not(.toasts)")) return;
  delete document.documentElement.dataset.entrada;
  vigia.disconnect();
}).observe(raiz, { childList: true });

// a tela vai no evento de erro como o modelo da rota: é o que o aviso ao dono mostra («qual tela quebrou»)
agendarObservabilidade(() => session.token, () => router.state.matches.at(-1)?.fullPath);
