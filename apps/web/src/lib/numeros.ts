// Números e moedas que as telas usam em tabelas, gráficos e relatórios. Ficam fora de lib/format.ts
// para que só as telas que os usam (carregadas sob demanda) levem o código: o JS inicial não cresce.
// Cada Intl.NumberFormat é criado uma vez, aqui no módulo (ou na primeira vez que um par de casas é pedido).

import { arred, decimalApi, paraCentavos, parseNum } from "@nitrous/numeros";

const brlSemCentavosFmt = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", maximumFractionDigits: 0 });
const brlCustoFmt = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", minimumFractionDigits: 2, maximumFractionDigits: 4 });
const percentualFmt = new Intl.NumberFormat("pt-BR", { style: "percent", maximumFractionDigits: 1 });
const compactoFmt = new Intl.NumberFormat("pt-BR", { notation: "compact", maximumFractionDigits: 1 });

// Um formatador por par (mínimo, máximo) de casas, criado na primeira vez que o par é pedido e guardado para as seguintes.
const formatos = new Map<string, Intl.NumberFormat>();
const formato = (minimo: number, maximo: number) => {
  const chave = `${minimo}-${maximo}`;
  let f = formatos.get(chave);
  if (!f) formatos.set(chave, (f = new Intl.NumberFormat("pt-BR", { minimumFractionDigits: minimo, maximumFractionDigits: maximo })));
  return f;
};

/** Moeda BRL sem centavos (arredonda): 1234.5 → «R$ 1.235». */
export const brlSemCentavos = (n: number) => brlSemCentavosFmt.format(n);
/** Custo unitário, de 2 a 4 casas: 12.3456 → «R$ 12,3456»; null, undefined ou "" → «—». */
export const brlCusto = (n: number | string | null | undefined) => (n === null || n === undefined || n === "" ? "—" : brlCustoFmt.format(Number(n)));
/** Número com exatamente `casas` casas decimais (qualquer inteiro de casas): (2.5, 2) → «2,50». */
export const numeroCasas = (n: number, casas: number) => formato(casas, casas).format(n);
/** Número com até `casas` casas decimais (qualquer inteiro de casas), sem zeros sobrando: (2.5, 3) → «2,5». */
export const numeroAte = (n: number, casas: number) => formato(0, casas).format(n);
/** Número entre `minimo` e `maximo` casas decimais: (2.5, 2, 4) → «2,50»; (0.12345, 2, 4) → «0,1235». */
export const numeroEntre = (n: number, minimo: number, maximo: number) => formato(minimo, maximo).format(n);
/** Inteiro: 2.5 → «3». */
export const inteiro = (n: number) => formato(0, 0).format(n);
/** Razão em porcentagem (0.1234 → «12,3%»), com 1 casa. */
export const porcentagem = (razao: number) => percentualFmt.format(razao);
/** Porcentagem já em pontos (12.3456 → «12,35%»), de 2 a 3 casas. */
export const porcentoDecimal = (v: number) => numeroEntre(v, 2, 3) + "%";
/** Número abreviado com 1 casa: 12345 → «12,3 mil». */
export const compacto = (n: number) => compactoFmt.format(n);

// Formatos «planos»: vírgula decimal e SEM separador de milhar (diferente de numeroCasas, que agrupa).
// Servem a textos curtos que já saíam assim e a `<input>` (o valor digitado não pode ter ponto de milhar).
/** `casas` casas com vírgula, sem milhar: (1234.5, 2) → «1234,50». Não use no lugar de numeroCasas em tela de valor grande. */
export const numeroPlano = (n: number, casas: number) => virgula(n.toFixed(casas));
/** Decimal que já vem em texto («12.5», da API ou de `String(n)`) com vírgula: troca só o PRIMEIRO ponto, como o
 * `br.Virgula` do Go («1.234.5» → «1,234.5»); sem ponto ou vazio sai igual. Não agrupa milhar nem arredonda (DUP-74). */
export const virgula = (s: string) => s.replace(".", ",");

/** A quantidade como se lê na linha de produto: «un» não se escreve; outra unidade vai junto do número («12,5 kg», «3 CX»). */
export const comUnidade = (quantidade: string, unidade?: string | null) => (!unidade || /^(un|und|unid)\.?$/i.test(unidade.trim()) ? quantidade : `${quantidade} ${unidade}`);
/** Peso da nota: «12.500» (três casas, da API) → «12,500»; o que a pessoa digitou diferente disso sai igual. */
export const pesoTela = (s?: string) => (s && /^\d+\.\d{3}$/.test(s) ? virgula(s) : s);
/** Micro-dólares em um dólar: o custo e os tetos de IA são guardados em micro-dólares. */
export const MICRO_POR_USD = 1_000_000;
/** Dólar a partir de micro-unidades (custo de IA): 1_500_000 → «US$ 1,50». */
export const usdDeMicro = (micro: number) => `US$ ${numeroPlano(micro / MICRO_POR_USD, 2)}`;
/** Micro-dólares (texto da API) para o campo digitado em US$: "1500000" → "1,5"; vazio continua vazio. */
export const usdDeMicroEditavel = (micro: string) => (micro === "" ? "" : virgula(String(Number(micro) / MICRO_POR_USD)));
/** US$ no formato da API ("1.5") para micro-dólares: "1500000"; vazio continua vazio. */
export const microDeUsd = (usd: string) => (usd === "" ? "" : String(Math.round(Number(usd) * MICRO_POR_USD)));
/** Tamanho em KB, no mínimo 1: 0 → «1 KB», 1536 → «2 KB». */
export const kbArquivo = (bytes: number) => `${Math.max(1, Math.round(bytes / 1024))} KB`;
/** Tamanho de arquivo: a partir de 1 GB mostra GB e a partir de 1 MB mostra MB, com 1 casa («1,5 MB»); abaixo, KB (`kbArquivo`). */
export const tamanhoArquivo = (bytes: number) => (bytes >= 1 << 30 ? `${numeroPlano(bytes / (1 << 30), 1)} GB` : bytes >= 1 << 20 ? `${numeroPlano(bytes / (1 << 20), 1)} MB` : kbArquivo(bytes));
/** Distância em metros: abaixo de 1000 «350 m»; a partir daí km com 1 casa («1,5 km»). */
export const distanciaCurta = (m: number) => (m >= 1000 ? `${numeroPlano(m / 1000, 1)} km` : `${m} m`);

// ---------- ler e escrever número digitado no formato brasileiro (DUP-51) ----------
// `parseNum` e `decimalApi` moram em @nitrous/numeros (o console do dono usa a mesma conta); aqui são reexportadas.
// `arred` e `paraCentavos` (DUP-87) também: a conta de arredondar das telas é uma só.
export { arred, decimalApi, paraCentavos, parseNum };
/** 12.5 → "12,50" */
export const n2 = (v: number | string | undefined | null) => {
  const n = parseNum(v as string);
  return Number.isFinite(n) ? numeroCasas(n, 2) : "";
};
/** quantidade sem zeros sobrando: 3 → "3"; 2.5 → "2,5" */
export const qtd = (v: number | string | undefined | null, casas = 3) => {
  const n = parseNum(v as string);
  return Number.isFinite(n) ? numeroAte(n, casas) : "—";
};
/** valor para enviar à API ("12,50" → "12.50"); vazio continua vazio */
export const apiNum = (s: string | undefined | null) => {
  const texto = decimalApi(s ?? "");
  if (/^-?\d+(?:\.\d*)?$/.test(texto)) return texto.includes(".") ? texto.replace(/0+$/, "").replace(/\.$/, "") : texto;
  const n = parseNum(texto);
  return Number.isFinite(n) ? String(n) : "";
};

/** Formata um valor já informado, preservando a precisão para que a API possa validá-lo. */
export function decimalEditavel(v: string | number | undefined | null, minimo: number) {
  if (v == null || v === "") return "";
  const texto = decimalApi(String(v));
  const partes = /^(-?\d+)(?:\.(\d*))?$/.exec(texto);
  if (!partes) return String(v);
  const fracao = (partes[2] ?? "").replace(/0+$/, "").padEnd(minimo, "0");
  // Sem separador de milhares quando não há vírgula, para evitar confundir com a forma da API.
  return fracao ? partes[1].replace(/\B(?=(\d{3})+(?!\d))/g, ".") + "," + fracao : partes[1];
}
/** Quantidade para abrir num campo editável (UX-63): «12345.000» → «12345», nunca «12.345» (o `qtd()` agrupa milhar e o `apiNum` leria 12,345). */
export const quantidadeEditavel = (v: string | number | undefined | null) => decimalEditavel(v, 0);
