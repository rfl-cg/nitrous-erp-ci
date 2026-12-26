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

// FNV-1a: espalha os ids entre as cores
const espalha = (id: string) => [...id].reduce((h, c) => Math.imul(h ^ c.charCodeAt(0), 16777619) >>> 0, 2166136261);

/**
 * A cor de cada loja sai do id: não muda ao renomear, e até `CORES` lojas nenhuma repete. Empate vai para a próxima cor livre, pela
 * ordem dos ids (UUIDv7, ou seja, de criação): loja nova não troca a cor das antigas.
 */
export function coresDasLojas(ids: readonly string[]): Map<string, number> {
  const usadas = new Set<number>();
  const cores = new Map<string, number>();
  for (const id of [...ids].sort()) {
    let cor = espalha(id) % CORES;
    while (usadas.size < CORES && usadas.has(cor)) cor = (cor + 1) % CORES;
    usadas.add(cor);
    cores.set(id, cor);
  }
  return cores;
}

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
