// Texto de busca no navegador, num lugar só: sem acento e sem diferenciar maiúsculas, todas as palavras em qualquer ordem (como
// o servidor, `platform/busca`). Serve ao catálogo do vendedor, ao destaque das sugestões e ao aviso de resultados semelhantes.

import { digits } from "./format.ts";

/** Letra a letra, para o texto normalizado ter o mesmo tamanho do original (e os trechos casarem com ele). */
export const plano = (s: string) => Array.from(s, (c) => (c.normalize("NFD")[0] ?? c).toLowerCase()).join("");

/** Os limites da consulta digitada, os mesmos do servidor (`busca.MaxPalavras` e `busca.MaxTamanhoPalavra`, platform/busca/busca.go): só as 8 primeiras palavras, cada uma com até 64 letras (ROB-96). */
export const MAX_PALAVRAS = 8;
export const MAX_TAMANHO_PALAVRA = 64;

/** As palavras da consulta, sem acento e em minúsculas, cortadas como `busca.Termos` no servidor. */
export const palavrasDe = (q: string) =>
  plano(q)
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, MAX_PALAVRAS)
    .map((p) => (p.length > MAX_TAMANHO_PALAVRA ? Array.from(p).slice(0, MAX_TAMANHO_PALAVRA).join("") : p));

export type Trecho = { t: string; achou: boolean };

/** Divide o texto nos pedaços que casaram com alguma palavra da busca (para destacar). */
export function trechos(texto: string, q: string): Trecho[] {
  const ps = palavrasDe(q);
  if (!ps.length) return [{ t: texto, achou: false }];
  const base = plano(texto);
  const marca = new Array<boolean>(base.length).fill(false);
  for (const p of ps) {
    for (let i = base.indexOf(p); i >= 0; i = base.indexOf(p, i + p.length)) marca.fill(true, i, i + p.length);
  }
  const out: Trecho[] = [];
  const chars = Array.from(texto);
  chars.forEach((c, i) => {
    const ult = out[out.length - 1];
    if (ult && ult.achou === marca[i]) ult.t += c;
    else out.push({ t: c, achou: marca[i] });
  });
  return out;
}

// Identificadores não são texto que a pessoa digita: um número curto casaria dentro de um deles.
const IDENTIFICADOR = /(^id$|_id$)/;

/** Todo o texto e os números de um registro, com um nível de listas e objetos (variações, situação). */
function textoDe(v: unknown, nivel = 0): string[] {
  if (typeof v === "number") return [String(v)];
  if (typeof v === "string") {
    const digitos = digits(v);
    // documento, telefone e CEP formatados também são achados só pelos dígitos
    return digitos.length >= 3 && digitos.length !== v.length ? [v, digitos] : [v];
  }
  if (!v || typeof v !== "object" || nivel > 1) return [];
  return Object.entries(v).flatMap(([k, x]) => (IDENTIFICADOR.test(k) ? [] : textoDe(x, nivel + 1)));
}

/**
 * Nenhum resultado tem o que foi digitado: todos vieram pelo som parecido ou pela tolerância a erro de digitação
 * (motor-63). A tela avisa com `tituloSemelhantes`.
 */
export function soSemelhantes(q: string, itens: readonly unknown[]): boolean {
  const ps = palavrasDe(q.replace(/^#/, ""));
  if (!ps.length || !itens.length) return false;
  return !itens.some((i) => {
    const texto = plano(textoDe(i).join(" "));
    return ps.every((p) => texto.includes(p));
  });
}

export const tituloSemelhantes = (q: string) => `Resultados semelhantes a “${q.trim()}”`;

/** A opção contém todas as palavras digitadas (filtro de listas já carregadas). */
export function contemPalavras(texto: string, q: string) {
  const base = plano(texto);
  return palavrasDe(q).every((p) => base.includes(p));
}

/** Acima disto uma lista suspensa ganha campo de busca. */
export const MUITAS_OPCOES = 10;
