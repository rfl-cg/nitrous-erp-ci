// IA-01: porta de entrada do Assistente. Quem não é o Shell (a ajuda, a busca Ctrl K) só dispara este evento; o Shell abre o painel.
export type PedidoAssistente = { pergunta?: string; contexto?: string; enviar?: boolean; gravar?: boolean; ligar?: boolean };
export const EVENTO_ASSISTENTE = "nitrous:assistente";
export function abrirAssistente(p: PedidoAssistente = {}) {
  window.dispatchEvent(new CustomEvent<PedidoAssistente>(EVENTO_ASSISTENTE, { detail: p }));
}
