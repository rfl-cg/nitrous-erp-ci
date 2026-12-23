import type { ApiError } from "@nitrous/api-client";
import { api } from "./session";

// Convite de quem vai usar o sistema, pelo cadastro de funcionários (link de uso único). Usado pelo primeiro acesso (E-04) e
// pelo «Configurar o Nitrous» (ONB-02), que também manda o link pelo WhatsApp da empresa.

export type NovoConvite = { nome: string; email: string; grupo_id: string; lojas: string[]; whatsapp?: string };

export const convidarFuncionario = (c: NovoConvite) =>
  api.call(api.client.POST("/funcionarios", {
    body: { nome: c.nome.trim(), email: c.email.trim().toLowerCase(), lojas: c.lojas, acesso: { permitir: true, grupo_id: c.grupo_id, convidar: true, ...(c.whatsapp ? { convidar_whatsapp: c.whatsapp.trim() } : {}) } },
  }));

/** Erros do servidor nos campos do formulário de convite (`conv_nome`, `conv_email`…). */
export function errosDoConvite(e: ApiError): Record<string, string> {
  const m: Record<string, string> = {};
  for (const [k, v] of Object.entries(e.fields)) m[k === "email" ? "conv_email" : k === "nome" ? "conv_nome" : k === "lojas" ? "conv_lojas" : k === "acesso.convidar_whatsapp" ? "conv_whatsapp" : k.startsWith("acesso") ? "conv_grupo" : k] = v;
  return m;
}
