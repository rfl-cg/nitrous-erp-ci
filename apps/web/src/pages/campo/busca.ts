// Busca do catálogo de campo: sem acento, sem diferenciar maiúsculas, todas as palavras em qualquer ordem (como o servidor).

/** Letra a letra, para o texto normalizado ter o mesmo tamanho do original (e os trechos casarem com ele). */
export const plano = (s: string) => Array.from(s, (c) => (c.normalize("NFD")[0] ?? c).toLowerCase()).join("");

/** Os limites da consulta digitada, os mesmos do servidor (`busca.MaxPalavras` e `busca.MaxTamanhoPalavra`, platform/busca/busca.go): só as 8 primeiras palavras, cada uma com até 64 letras (ROB-96). */
export const MAX_PALAVRAS = 8;
export const MAX_TAMANHO_PALAVRA = 64;

/** As palavras da consulta, sem acento e em minúsculas, cortadas como `busca.Termos` no servidor. Usada pela busca do catálogo e dos clientes e pelo destaque (`trechos`). */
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
