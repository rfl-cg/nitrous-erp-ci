// Códigos de barras em SVG, sem dependências: EAN-13 (quando o código tem 13 dígitos válidos), Code 128-B (o resto) e Code 128-C (chave de acesso, em pares de dígitos).

const L = ["0001101", "0011001", "0010011", "0111101", "0100011", "0110001", "0101111", "0111011", "0110111", "0001011"];
const G = ["0100111", "0110011", "0011011", "0100001", "0011101", "0111001", "0000101", "0010001", "0001001", "0010111"];
const R = L.map((p) => p.replace(/./g, (c) => (c === "0" ? "1" : "0")));
const PARIDADE = ["LLLLLL", "LLGLGG", "LLGGLG", "LLGGGL", "LGLLGG", "LGGLLG", "LGGGLL", "LGLGLG", "LGLGGL", "LGGLGL"];

/** Dígito verificador de qualquer GTIN (8, 12, 13 ou 14 dígitos): `base` é o código sem o último dígito. Pesos 3 e 1, da direita para a esquerda. */
export function digitoGtin(base: string) {
  let s = 0;
  for (let i = 0; i < base.length; i++) s += Number(base[base.length - 1 - i]) * (i % 2 ? 1 : 3);
  return String((10 - (s % 10)) % 10);
}

export const digitoEAN13 = (base12: string) => digitoGtin(base12);

export const eanValido = (c: string) => /^\d{13}$/.test(c) && digitoEAN13(c.slice(0, 12)) === c[12];

/** GTIN de verdade (EAN-8, UPC-A, EAN-13 ou ITF-14) com o dígito verificador certo. */
export const gtinValido = (c: string) => /^(\d{8}|\d{12}|\d{13}|\d{14})$/.test(c) && digitoGtin(c.slice(0, -1)) === c[c.length - 1];

/** Módulos (1 = barra) do EAN-13. */
export function ean13(c: string): string {
  const par = PARIDADE[Number(c[0])];
  let bits = "101";
  for (let i = 1; i <= 6; i++) bits += (par[i - 1] === "L" ? L : G)[Number(c[i])];
  bits += "01010";
  for (let i = 7; i <= 12; i++) bits += R[Number(c[i])];
  return bits + "101";
}

// Code 128: larguras (barra, espaço, …) dos símbolos 0–106.
const C128 =
  "212222 222122 222221 121223 121322 131222 122213 122312 132212 221213 221312 231212 112232 122132 122231 113222 123122 123221 223211 221132 221231 213212 223112 312131 311222 321122 321221 312212 322112 322211 212123 212321 232121 111323 131123 131321 112313 132113 132311 211313 231113 231311 112133 112331 132131 113123 113321 133121 313121 211331 231131 213113 213311 213131 311123 311321 331121 312113 312311 332111 314111 221411 431111 111224 111422 121124 121421 141122 141221 112214 112412 122114 122411 142112 142211 241211 221114 413111 241112 134111 111242 121142 121241 114212 124112 124211 411212 421112 421211 212141 214121 412121 111143 111341 131141 114113 114311 411113 411311 113141 114131 311141 411131 211412 211214 211232 2331112".split(
    " ",
  );

/** Valores (símbolos) do Code 128 para um texto. B: ASCII 32–126. C: pares de dígitos «00»–«99» (texto só com dígitos, em número par). */
export function code128Valores(txt: string, tabela: "B" | "C" = "B"): number[] {
  let vals: number[];
  if (tabela === "C") {
    if (!/^(\d{2})+$/.test(txt)) throw new Error("Code 128-C: o texto precisa ser só dígitos, em número par");
    vals = [105];
    for (let i = 0; i < txt.length; i += 2) vals.push(Number(txt.slice(i, i + 2)));
  } else {
    vals = [104];
    for (const ch of txt) {
      const c = ch.charCodeAt(0);
      vals.push(c >= 32 && c <= 126 ? c - 32 : 0);
    }
  }
  let soma = vals[0];
  for (let i = 1; i < vals.length; i++) soma += vals[i] * i;
  vals.push(soma % 103, 106);
  return vals;
}

/** Módulos do Code 128 (B por padrão; C para dígitos em pares, como a chave de acesso da NF-e). */
export function code128(txt: string, tabela: "B" | "C" = "B"): string {
  let bits = "";
  for (const v of code128Valores(txt, tabela)) {
    const w = C128[v];
    for (let i = 0; i < w.length; i++) bits += (i % 2 ? "0" : "1").repeat(Number(w[i]));
  }
  return bits;
}

/** SVG (string) do código de barras; o tamanho segue o contêiner (preserveAspectRatio none). Use `"C"` para a chave de acesso (44 dígitos): metade da largura do B. */
export function barcodeSVG(codigo: string, comNumero = true, tabela: "B" | "C" = "B"): string {
  const ean = tabela === "B" && eanValido(codigo);
  const bits = ean ? ean13(codigo) : code128(codigo, tabela);
  const quiet = ean ? 9 : 10;
  const w = bits.length + quiet * 2;
  const hBar = comNumero ? 70 : 100;
  let rects = "";
  let i = 0;
  while (i < bits.length) {
    if (bits[i] === "1") {
      let j = i;
      while (j < bits.length && bits[j] === "1") j++;
      // no EAN-13 as barras-guia descem um pouco
      const guia = ean && comNumero && (i < 3 || (i >= 45 && i < 50) || i >= 92);
      rects += `<rect x="${i + quiet}" y="0" width="${j - i}" height="${guia ? hBar + 8 : hBar}"/>`;
      i = j;
    } else i++;
  }
  const texto = comNumero ? `<text x="${w / 2}" y="96" font-size="16" text-anchor="middle" font-family="monospace" letter-spacing="2">${codigo.replace(/[<&>]/g, "")}</text>` : "";
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} 100" preserveAspectRatio="none" width="100%" height="100%"><g fill="#000">${rects}</g>${texto}</svg>`;
}
