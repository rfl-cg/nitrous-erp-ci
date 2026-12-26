import { api, comRenovacao } from "../session";

/**
 * CD-14: além do Sentry, o relato entra na fila de suporte do dono da plataforma (que responde por e-mail). Melhor esforço: se falhar,
 * o relato já foi ao Sentry e a pessoa não é incomodada. O código do relato evita chamado repetido se o envio for refeito.
 */
export async function abrirChamado(relatoId: string, mensagem: string): Promise<void> {
  try {
    await comRenovacao(() => api.call(api.client.POST("/suporte/chamados", { body: { mensagem: mensagem.slice(0, 4000), origem_id: relatoId.slice(0, 40) } })));
  } catch {
    // melhor-esforço: sem fila de suporte agora: o relato já está no Sentry
  }
}
