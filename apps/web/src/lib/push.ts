// Web Push (LX-12): o consentimento é por aparelho (esta assinatura do navegador) e por categoria de aviso. Nada é pedido sozinho:
// só o botão «Ativar neste aparelho» das preferências pede a permissão do navegador. Sair da conta cancela a assinatura daqui.
import { api } from "./session";
import { registroParaPush } from "./offline/pwa";

export const pushSuportado = () => typeof window !== "undefined" && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;

const paraBytes = (b64url: string) => {
  const b64 = (b64url + "=".repeat((4 - (b64url.length % 4)) % 4)).replace(/-/g, "+").replace(/_/g, "/");
  return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
};

/** «Edge no Windows», «Chrome no Android»: para a pessoa reconhecer o aparelho na lista. */
export function rotuloDoAparelho(ua = navigator.userAgent) {
  const nav = /Edg\//.test(ua) ? "Edge" : /OPR\//.test(ua) ? "Opera" : /Firefox\//.test(ua) ? "Firefox" : /Chrome\//.test(ua) ? "Chrome" : /Safari\//.test(ua) ? "Safari" : "Navegador";
  const so = /Android/.test(ua) ? "Android" : /iPhone|iPad/.test(ua) ? "iOS" : /Windows/.test(ua) ? "Windows" : /Mac OS/.test(ua) ? "macOS" : /Linux/.test(ua) ? "Linux" : "";
  return so ? `${nav} no ${so}` : nav;
}

/** A assinatura deste aparelho (se já ativou), ou null. */
export async function assinaturaDeste(): Promise<PushSubscription | null> {
  if (!pushSuportado()) return null;
  const reg = await registroParaPush();
  return (await reg?.pushManager.getSubscription()) ?? null;
}

/** Ativa o push neste aparelho com as categorias dadas (pede a permissão do navegador na primeira vez). */
export async function ativarNesteAparelho(chavePublica: string, categorias: string[]) {
  if (!pushSuportado()) throw new Error("Este navegador não recebe notificações push.");
  if (Notification.permission === "denied") throw new Error("As notificações estão bloqueadas neste navegador. Libere-as nas configurações do site.");
  if ((await Notification.requestPermission()) !== "granted") throw new Error("Sem a permissão do navegador, o push não é ativado.");
  const reg = await registroParaPush();
  if (!reg) throw new Error("O aplicativo ainda não está pronto para receber push neste navegador.");
  const sub = (await reg.pushManager.getSubscription()) ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: paraBytes(chavePublica) }));
  return enviarEscolha(sub, categorias);
}

/** Grava as categorias aceitas neste aparelho (a assinatura já existe). */
export function enviarEscolha(sub: PushSubscription, categorias: string[]) {
  const j = sub.toJSON();
  return api.call(api.client.PUT("/notificacoes/push/aparelho", { body: { endpoint: sub.endpoint, p256dh: j.keys?.p256dh ?? "", auth: j.keys?.auth ?? "", rotulo: rotuloDoAparelho(), categorias } }));
}

/** Desliga o push neste aparelho: cancela no navegador e no servidor. */
export async function desativarNesteAparelho() {
  const sub = await assinaturaDeste();
  if (!sub) return;
  await api.call(api.client.DELETE("/notificacoes/push/aparelho", { params: { query: { endpoint: sub.endpoint } } })).catch(() => undefined); // melhor-esforço: se o servidor não responder, o aparelho sai da lista quando o serviço de push disser 404/410
  await sub.unsubscribe().catch(() => undefined); // melhor-esforço: o navegador já pode ter cancelado a assinatura
}

/** Ao sair da conta: o aparelho deixa de receber os avisos desta pessoa (chamar antes de encerrar a sessão). */
export async function cancelarPushAoSair() {
  if (!pushSuportado()) return;
  await desativarNesteAparelho().catch(() => undefined); // melhor-esforço: a saída da conta segue; o aparelho some depois pelo 404/410 do serviço de push
}
