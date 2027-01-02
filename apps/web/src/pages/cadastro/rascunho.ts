// SAAS-04: o que sobrevive ao recarregar a página no cadastro com plano. A senha nunca é guardada.
import { apagar, gravarJson, lerJson } from "../../lib/armazenamento";
import { novoId } from "../../lib/id";
import type { Ciclo } from "./resumo";

const CHAVE = "nitrous.cadastro-plano";
/** Rascunho mais velho que isto não volta: a aba pode ter ficado aberta e passado a outra pessoa. */
const VALIDADE_MS = 60 * 60_000;

export type Rascunho = {
  passo: number;
  nome: string;
  email: string;
  empresa: string;
  cnpj: string;
  plano: string | null;
  ciclo: Ciclo;
  servicos: string[];
  cupom: string;
  /** `Idempotency-Key` do envio: a mesma depois de recarregar, para o reenvio não criar outra empresa. */
  chave: string;
};

const vazio = (): Rascunho => ({ passo: 0, nome: "", email: "", empresa: "", cnpj: "", plano: null, ciclo: "mensal", servicos: [], cupom: "", chave: novoId() });

export function lerRascunho(): Rascunho {
  const base = vazio();
  const g = lerJson("sessao", CHAVE, null) as (Partial<Rascunho> & { gravadoEm?: number }) | null;
  if (!g || typeof g !== "object") return base;
  if (typeof g.gravadoEm !== "number" || Date.now() - g.gravadoEm > VALIDADE_MS) {
    apagarRascunho();
    return base;
  }
  const texto = (v: unknown, padrao: string) => (typeof v === "string" ? v : padrao);
  return {
    passo: g.passo === 1 || g.passo === 2 ? g.passo : 0,
    nome: texto(g.nome, ""),
    email: texto(g.email, ""),
    empresa: texto(g.empresa, ""),
    cnpj: texto(g.cnpj, ""),
    plano: typeof g.plano === "string" ? g.plano : null,
    ciclo: g.ciclo === "anual" ? "anual" : "mensal",
    servicos: Array.isArray(g.servicos) ? g.servicos.filter((s): s is string => typeof s === "string") : [],
    cupom: texto(g.cupom, ""),
    chave: texto(g.chave, base.chave),
  };
}

export const guardarRascunho = (r: Rascunho) => void gravarJson("sessao", CHAVE, { ...r, gravadoEm: Date.now() });
export const apagarRascunho = () => void apagar("sessao", CHAVE);
