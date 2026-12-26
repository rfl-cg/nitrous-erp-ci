// Verificação em duas etapas (YT-04): chamadas da conta, com sessão. A entrada (sem sessão) fica em lib/session.ts.
import { api, comRenovacao } from "./session";

export const duasEtapas = {
  estado: () => comRenovacao(() => api.call(api.client.GET("/auth/2fa"))),
  iniciar: () => comRenovacao(() => api.call(api.client.POST("/auth/2fa/iniciar"))),
  ativar: (codigo: string) => comRenovacao(() => api.call(api.client.POST("/auth/2fa/ativar", { body: { codigo } }))),
  novosCodigos: (codigo: string) => comRenovacao(() => api.call(api.client.POST("/auth/2fa/codigos", { body: { codigo } }))),
  desligar: (codigo: string) => comRenovacao(() => api.call(api.client.POST("/auth/2fa/desligar", { body: { codigo } }))),
  /** O comprovante do código que o consentimento do OAuth do MCP exige (amarrado ao aplicativo e ao PKCE do pedido; vale uma vez). */
  provaOAuth: (codigo: string, clientId: string, codeChallenge: string) => comRenovacao(() => api.call(api.client.POST("/auth/2fa/oauth", { body: { codigo, client_id: clientId, code_challenge: codeChallenge } }))),
  /** Envia um código (pelo canal escolhido) que vale como segundo fator de uma ação sensível. */
  enviarCodigo: () => comRenovacao(() => api.call(api.client.POST("/auth/2fa/codigo/enviar"))),
  redefinir: (userId: string) => api.call(api.client.POST("/usuarios/{id}/2fa/redefinir", { params: { path: { id: userId } } })),
  configurarEntrada: (desafio: string) => api.call(api.client.POST("/auth/2fa/configurar", { body: { desafio } })),
};
