// INT-01: volta da Central de integrações para a tela de origem. Só caminhos internos; o destino fica na sessão do navegador
// (o OAuth sai do site e volta sem o parâmetro), amarrado a quem pediu e vence em 30 min.
import { apagar, gravarJson, lerJson } from "./armazenamento";

const CHAVE = "nitrous.integracoes.voltar";
const VALIDADE_MS = 30 * 60 * 1000;

/** Aceita só caminho interno («/vendas?x=1»). Recusa endereço externo, «//», «\», controles e a própria Central. */
export function voltarSeguro(v: unknown): string | null {
  if (typeof v !== "string" || v.length === 0 || v.length > 500) return null;
  if (!v.startsWith("/") || v.startsWith("//")) return null;
  if (/[\\\u0000-\u001f]/.test(v)) return null;
  if (v === "/configuracoes/integracoes" || v.startsWith("/configuracoes/integracoes?") || v.startsWith("/configuracoes/integracoes/")) return null;
  return v;
}

/** Quem está logado: usuário + empresa (o «quem sou eu» não traz o id da empresa). */
export type QuemVolta = { userId: string; tenant: string };

export function limparVoltar() {
  apagar("sessao", CHAVE);
}

/** Guarda o destino; sem destino válido apaga o que havia (não sobra volta antiga). */
export function guardarVoltar(app: string | null | undefined, voltar: string | null | undefined, quem: QuemVolta) {
  const ok = voltarSeguro(voltar);
  if (!app || !ok) return limparVoltar();
  // sem armazenamento: só deixa de voltar sozinho
  gravarJson("sessao", CHAVE, { path: ok, app, userId: quem.userId, tenantId: quem.tenant, savedAt: Date.now() });
}

/** Lê e apaga o destino guardado para o aplicativo; nada se for de outro usuário/empresa, de outro app ou velho. */
export function consumirVoltar(app: string | null | undefined, quem: QuemVolta): string | null {
  const o = lerJson<{ path?: string; app?: string; userId?: string; tenantId?: string; savedAt?: number } | null>("sessao", CHAVE, null);
  if (!o || typeof o !== "object") return null;
  if (app && o.app !== app) return null;
  apagar("sessao", CHAVE);
  if (o.userId !== quem.userId || o.tenantId !== quem.tenant) return null;
  if (typeof o.savedAt !== "number" || Date.now() - o.savedAt > VALIDADE_MS) return null;
  return voltarSeguro(o.path);
}
