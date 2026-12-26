// Celular e canal dos códigos (WA-01): cadastrar/confirmar o número do WhatsApp, escolher entre WhatsApp e e-mail, código como segundo
// fator e recuperar a senha por código. O e-mail vale sempre e é a reserva automática se o WhatsApp falhar.
import { api, comRenovacao } from "./session";

export const celular = {
  /** Público: o ambiente envia códigos (e-mail sempre; WhatsApp se houver provedor)? */
  disponivel: () => api.call(api.client.GET("/auth/codigos")),
  estado: () => comRenovacao(() => api.call(api.client.GET("/auth/celular"))),
  definir: (numero: string, senha_atual: string) => comRenovacao(() => api.call(api.client.POST("/auth/celular", { body: { numero, senha_atual } }))),
  reenviar: () => comRenovacao(() => api.call(api.client.POST("/auth/celular/reenviar"))),
  verificar: (codigo: string) => comRenovacao(() => api.call(api.client.POST("/auth/celular/verificar", { body: { codigo } }))),
  remover: (senha_atual: string) => comRenovacao(() => api.call(api.client.POST("/auth/celular/remover", { body: { senha_atual } }))),
  /** WA-02: aceita (ou deixa de aceitar) conversar com o Assistente pelo WhatsApp. */
  atendente: (ligado: boolean) => comRenovacao(() => api.call(api.client.PUT("/auth/celular/atendente", { body: { ligado } }))),
  canal: (canal: "whatsapp" | "email") => comRenovacao(() => api.call(api.client.POST("/auth/codigos/canal", { body: { canal } }))),
  codigoEnviar: () => comRenovacao(() => api.call(api.client.POST("/auth/2fa/codigo/enviar"))),
  codigoLigar: (codigo: string) => comRenovacao(() => api.call(api.client.POST("/auth/2fa/codigo/ligar", { body: { codigo } }))),
  codigoDesligar: (codigo: string) => comRenovacao(() => api.call(api.client.POST("/auth/2fa/codigo/desligar", { body: { codigo } }))),
  /** Entrada (sem sessão): envia o código a quem acertou a senha, pelo canal escolhido. */
  codigoEntrada: (desafio: string) => api.call(api.client.POST("/auth/2fa/codigo/entrada", { body: { desafio } })),
  /** Esqueci a senha por código: a resposta é sempre a mesma, haja conta ou não. */
  esqueciCodigo: (email: string) => api.call(api.client.POST("/auth/senha/esqueci-codigo", { body: { email } })),
  redefinirCodigo: (email: string, codigo: string, senha: string) => api.call(api.client.POST("/auth/senha/redefinir-codigo", { body: { email, codigo, senha } })),
  /** Só quem administra a plataforma: o número de WhatsApp que envia os códigos de todas as empresas. */
  plataformaEstado: () => comRenovacao(() => api.call(api.client.GET("/plataforma/whatsapp"))),
  plataformaConectar: (senha_atual: string, codigo?: string) => comRenovacao(() => api.call(api.client.POST("/plataforma/whatsapp/conectar", { body: { senha_atual, codigo } }))),
  plataformaDesconectar: (senha_atual: string, codigo?: string) => comRenovacao(() => api.call(api.client.POST("/plataforma/whatsapp/desconectar", { body: { senha_atual, codigo } }))),
};
