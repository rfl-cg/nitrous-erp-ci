// PWA do Modo vendedor (LX-00a): registro do service worker (só no escopo /campo, só no build de produção) e o aviso de «nova versão».
//  - O ERP no computador nunca passa pelo service worker: o escopo é «/campo».
//  - Versão nova instala e ESPERA; o app mostra «Nova versão disponível» e só ativa quando o vendedor toca em «Atualizar»
//    (trocar no meio de um pedido pode misturar chunks de versões diferentes).
//  - Instalar: guarda o `beforeinstallprompt` para uma tela oferecer «Instalar o app» depois (aqui só o gancho, sem tela).
//  - iOS: o Safari pode apagar IndexedDB e Cache Storage de um site que não é aberto por ~7 dias (e o app instalado na tela
//    de início escapa disso). Por isso o que está só no aparelho e ainda não subiu (fila, rascunhos) é o que mais importa
//    subir cedo; a prévia não mostra aviso para isso, então nada aparece na tela (veja docs/modulos/vendas-campo.md §18).
import { criarArmazem, useArmazem } from "../store-externo";

type EventoInstalar = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: "accepted" | "dismissed" }> };
type EstadoPwa = { atualizacaoPronta: boolean; instalavel: boolean };

const armazem = criarArmazem<EstadoPwa>({ atualizacaoPronta: false, instalavel: false });
const mudar = (p: Partial<EstadoPwa>) => armazem.mesclar(p);

let registro: ServiceWorkerRegistration | undefined;
let eventoInstalar: EventoInstalar | undefined;
let iniciado = false;

function vigiar(reg: ServiceWorkerRegistration) {
  // versão nova só conta como «atualização» quando já havia uma controlando a página (na primeira visita não há o que trocar)
  const novaEspera = () => {
    if (reg.waiting && navigator.serviceWorker.controller) mudar({ atualizacaoPronta: true });
  };
  novaEspera();
  reg.addEventListener("updatefound", () => {
    const novo = reg.installing;
    novo?.addEventListener("statechange", () => novo.state === "installed" && novaEspera());
  });
}

/** Registra o service worker e escuta o convite de instalação. Pode chamar várias vezes. */
export function iniciarPwa() {
  if (iniciado || typeof window === "undefined") return;
  iniciado = true;
  window.addEventListener("beforeinstallprompt", (e) => {
    e.preventDefault();
    eventoInstalar = e as EventoInstalar;
    mudar({ instalavel: true });
  });
  window.addEventListener("appinstalled", () => {
    eventoInstalar = undefined;
    mudar({ instalavel: false });
  });
  // em desenvolvimento o Vite não gera /sw.js (e um service worker velho atrapalharia o recarregamento a quente)
  if (!import.meta.env.PROD || !("serviceWorker" in navigator)) return;
  navigator.serviceWorker
    .register("/sw.js", { scope: "/campo" })
    .then((reg) => {
      registro = reg;
      vigiar(reg);
      // procura versão nova ao voltar para o app (o celular fica dias com ele aberto em segundo plano)
      // melhor-esforço: voltar ao app sem sinal é o normal no campo; a busca de versão nova repete na próxima volta
      document.addEventListener("visibilitychange", () => document.visibilityState === "visible" && void reg.update().catch(() => undefined));
    })
    // melhor-esforço: sem o service worker o app continua funcionando com rede (só não abre sem sinal); o registro é tentado de novo a cada abertura
    .catch(() => undefined);
}

/**
 * O registro do service worker para o Web Push (LX-12). É o mesmo `/sw.js` do Modo vendedor (um service worker só); o escopo é
 * «/campo», mas o push não depende dele. Devolve o registro já ativo, ou undefined quando o navegador não tem service worker (ou, em
 * desenvolvimento, quando ele não foi gerado). `getRegistration` e não `ready`: a tela de preferências está fora do escopo.
 */
export async function registroParaPush(): Promise<ServiceWorkerRegistration | undefined> {
  if (typeof navigator === "undefined" || !("serviceWorker" in navigator)) return undefined;
  let reg = registro ?? (await navigator.serviceWorker.getRegistration("/campo").catch(() => undefined)); // melhor-esforço: sem registro o push fica indisponível e a tela de preferências avisa
  if (!reg && import.meta.env.PROD) reg = await navigator.serviceWorker.register("/sw.js", { scope: "/campo" }).catch(() => undefined); // melhor-esforço: idem
  if (!reg) return undefined;
  registro = reg;
  if (reg.active) return reg;
  const nova = reg.installing ?? reg.waiting;
  if (!nova) return undefined;
  await new Promise<void>((ok) => nova.addEventListener("statechange", () => nova.state === "activated" && ok()));
  return reg;
}

/** Ativa a versão que está esperando e recarrega assim que ela assumir. */
export function aplicarAtualizacao() {
  const esperando = registro?.waiting;
  if (!esperando) return window.location.reload();
  navigator.serviceWorker.addEventListener("controllerchange", () => window.location.reload(), { once: true });
  esperando.postMessage("pular-espera");
}

/**
 * Abre o convite de instalação do navegador (só existe quando `instalavel`).
 * @public Sem chamador ainda: é para a tela de onboarding «No seu bolso» (docs/modulos/onboarding.md).
 */
export async function instalarApp(): Promise<"accepted" | "dismissed" | undefined> {
  const e = eventoInstalar;
  if (!e) return undefined;
  await e.prompt();
  const { outcome } = await e.userChoice;
  eventoInstalar = undefined;
  mudar({ instalavel: false });
  return outcome;
}

export const usePwa = () => useArmazem(armazem);
