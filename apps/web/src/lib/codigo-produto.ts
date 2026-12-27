// Casa o código lido (câmera, leitor Bluetooth ou digitado) com o produto do catálogo. Regra do LUXUS (L24), em TypeScript:
//  1. EXATO, contra `codigo_barras`, `codigo`, o código de cada variação e o de cada embalagem (OE-10: ler a caixa traz o produto e o
//     fator da caixa);
//  2. por NÚCLEO (os 12 dígitos que EAN-13 e ITF-14 têm em comum), só contra `codigo_barras` e só entre códigos de tamanho GTIN:
//     a caixa (ITF-14) encontra a unidade (EAN-13) e vice-versa. Nunca vale para o código interno: ali o último dígito é da casa
//     e jogá-lo fora funde produtos diferentes (SKUs 1020140001/2/3 viravam o mesmo item).
// Mais de um produto com o mesmo código ⇒ `ambiguo`: quem chama pergunta qual (nunca escolhe sozinho).
// Leitura com cara de GTIN e dígito verificador errado ⇒ `invalido` (a câmera leu torto): só se nada casou por código exato.
import { gtinValido } from "./barcode.ts";
import { digits } from "./format.ts";

/** O que a casa precisa saber de um item do catálogo (o `CampoItem` do servidor serve como está). */
export type EmbalagemLeitura = { id: string; nome: string; sigla: string; fator: string; codigo_barras: string; /** Preço próprio da embalagem; vazio = preço da unidade vezes o fator. */ preco?: string };
export type ItemLeitura = {
  id: string;
  codigo: string;
  codigo_barras: string;
  embalagens?: EmbalagemLeitura[];
  variacoes?: { codigo: string; item_id: string; embalagens?: EmbalagemLeitura[] }[];
};
export type VariacaoDe<I extends ItemLeitura> = NonNullable<I["variacoes"]>[number];

export type Alvo<I extends ItemLeitura> = {
  item: I;
  /** Preenchida quando o código lido é o de uma variação. */
  variacao?: VariacaoDe<I>;
  /** Preenchida quando o código lido é o de uma embalagem (a caixa): a quantidade é o fator dela. */
  embalagem?: EmbalagemLeitura;
  via: "exato" | "nucleo";
};

export type Casamento<I extends ItemLeitura> = {
  /** O código já limpo (o que foi comparado). */
  codigo: string;
  resultado: "unico" | "ambiguo" | "nenhum" | "invalido";
  candidatos: Alvo<I>[];
};

/** Núcleo mínimo para comparar: mais curto que isto casaria com qualquer coisa. */
const NUCLEO_MIN = 7;

/** Chave de comparação exata: sem espaço nem hífen, sem diferenciar maiúsculas (SKU `BR-0011` é o mesmo que `br0011`). */
const chave = (s: string | null | undefined) => (s ?? "").trim().replace(/[\s-]/g, "").toUpperCase();
const ehGtinPorTamanho = (d: string) => /^(\d{8}|\d{12}|\d{13}|\d{14})$/.test(d);

/**
 * QR costuma trazer mais que o código: URL, JSON ou campos separados por «|». Pega a maior sequência de 8 a 14 dígitos.
 * Texto que já parece um código (sem espaço, só letras, números e `-_./`) volta como veio.
 */
export function extrairCodigo(bruto: string): string {
  const t = bruto.trim();
  if (/^[A-Za-z0-9._\-/]{1,40}$/.test(t)) return t;
  const achados = t.match(/\d{8,14}/g) ?? [];
  return achados.sort((a, b) => b.length - a.length)[0] ?? t;
}

/**
 * Os dígitos que EAN-13 e ITF-14 têm em comum: sem o verificador do fim e, no ITF-14, sem o indicador do começo.
 * Zeros à esquerda caem (o mesmo código aparece com e sem eles; UPC-A é EAN-13 com um zero na frente).
 */
export function nucleo(codigo: string): string {
  const d = digits(codigo);
  if (d.length < 8) return d.replace(/^0+/, "");
  const semVerificador = d.slice(0, -1);
  const corpo = d.length >= 14 ? semVerificador.slice(d.length - 13) : semVerificador;
  return corpo.replace(/^0+/, "");
}

/** Procura o código lido no catálogo (veja o cabeçalho para a regra). */
export function casarCodigo<I extends ItemLeitura>(lido: string, itens: readonly I[]): Casamento<I> {
  const codigo = extrairCodigo(lido);
  const alvoChave = chave(codigo);
  if (!alvoChave) return { codigo, resultado: "nenhum", candidatos: [] };

  const achados = new Map<string, Alvo<I>>();
  const guardar = (a: Alvo<I>) => {
    const k = (a.variacao as { item_id: string } | undefined)?.item_id ?? a.item.id;
    if (!achados.has(k)) achados.set(k, a);
  };

  for (const item of itens) {
    if (chave(item.codigo_barras) === alvoChave || chave(item.codigo) === alvoChave) guardar({ item, via: "exato" });
    for (const e of item.embalagens ?? []) if (e.codigo_barras && chave(e.codigo_barras) === alvoChave) guardar({ item, embalagem: e, via: "exato" });
    for (const v of item.variacoes ?? []) {
      if (chave(v.codigo) === alvoChave) guardar({ item, variacao: v as VariacaoDe<I>, via: "exato" });
      for (const e of v.embalagens ?? []) if (e.codigo_barras && chave(e.codigo_barras) === alvoChave) guardar({ item, variacao: v as VariacaoDe<I>, embalagem: e, via: "exato" });
    }
  }
  const resposta = (): Casamento<I> => {
    const candidatos = [...achados.values()];
    return { codigo, resultado: candidatos.length === 0 ? "nenhum" : candidatos.length === 1 ? "unico" : "ambiguo", candidatos };
  };
  if (achados.size) return resposta();

  const d = digits(codigo);
  // só código feito de dígitos entra no núcleo; com a letra no meio é SKU
  if (!/^[\d\s-]+$/.test(codigo) || !ehGtinPorTamanho(d)) return resposta();
  if (!gtinValido(d)) return { codigo, resultado: "invalido", candidatos: [] };
  const alvoNucleo = nucleo(d);
  if (alvoNucleo.length < NUCLEO_MIN) return resposta();
  for (const item of itens) {
    const b = digits(item.codigo_barras);
    if (ehGtinPorTamanho(b) && nucleo(b) === alvoNucleo) guardar({ item, via: "nucleo" });
  }
  return resposta();
}
