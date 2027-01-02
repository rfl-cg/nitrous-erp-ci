// SELETOR-63: regras puras do seletor de loja. A marca desenhada de quem não tem logomarca vale só na tela: nunca é salva como
// `logo_id`, porque a logomarca salva sai impressa nos documentos.
import { semAcento } from "../lib/texto.ts";

/** Quantas cores há em `lojas.css` (`.mlj.c0` a `.mlj.c7`). */
export const CORES = 8;

/** A letra da marca: a primeira letra ou número do nome; num nome sem nenhum (só emoji), o primeiro caractere. */
export function inicialDaLoja(nome: string): string {
  const s = nome.trim();
  return (s.match(/[\p{L}\p{N}]/u)?.[0] ?? [...s][0] ?? "?").toLocaleUpperCase("pt-BR");
}

/**
 * A cor de cada loja sai da `ordem` que o servidor dá (1 a 8, pela criação entre todas as da empresa, inativas inclusive): é a mesma
 * para qualquer pessoa, não muda ao renomear nem ao inativar outra, e até `CORES` lojas criadas em sequência nenhuma repete.
 */
export const corDaLoja = (loja: { ordem?: number } | undefined) => ((loja?.ordem || 1) - 1) % CORES;

const chaveDoNome = (nome: string) => semAcento(nome.trim().replace(/\s+/g, " "));

/** Ids das lojas cujo nome outra também tem (sem acento e sem caixa): essas mostram o CNPJ embaixo. */
export function nomesRepetidos(lojas: readonly { id: string; nome: string }[]): Set<string> {
  const porNome = new Map<string, string[]>();
  for (const l of lojas) porNome.set(chaveDoNome(l.nome), [...(porNome.get(chaveDoNome(l.nome)) ?? []), l.id]);
  return new Set([...porNome.values()].filter((ids) => ids.length > 1).flat());
}

/** A busca da faixa: pelo nome (sem acento) ou pelos números do CNPJ. */
export function lojaCombina(l: { nome: string; cnpj?: string | null }, busca: string): boolean {
  const q = semAcento(busca.trim());
  if (!q) return true;
  const numeros = q.replace(/[\s./-]/g, "");
  return chaveDoNome(l.nome).includes(q) || (/^\d+$/.test(numeros) && (l.cnpj ?? "").includes(numeros));
}
