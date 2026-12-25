// Contraste dos tokens de apps/web/src/styles.css nos dois temas (tema claro «Nítido», 25/12/2026).
// Texto >= 4,5:1; contorno de controle, anel de foco e opção escolhida >= 3:1 (WCAG 2.2, 1.4.3 e 1.4.11).
// Rodado por scripts/check-contraste.test.mjs (scripts/testes-node.sh). `node scripts/check-contraste.mjs` imprime a tabela.
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

export const CSS = fileURLToPath(new URL("../apps/web/src/styles.css", import.meta.url));

// Os dois blocos de cor, achados pelo seletor (o tema claro vale também para o `.cp-apr`).
export function tokens(css) {
  const limpo = css.replace(/\/\*[\s\S]*?\*\//g, "");
  const bloco = (seletor) => {
    const i = limpo.indexOf(seletor);
    if (i < 0) throw new Error(`styles.css sem o bloco ${seletor}`);
    const a = limpo.indexOf("{", i), b = limpo.indexOf("}", a);
    return Object.fromEntries([...limpo.slice(a + 1, b).matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)].map((m) => [m[1], m[2].trim()]));
  };
  const claro = bloco(":root, .cp-apr");
  return { claro, escuro: { ...claro, ...bloco('[data-theme="dark"], :root:where(') } };
}

export function cor(mapa, nome) {
  let v = mapa[nome];
  while (v?.startsWith("var(")) v = mapa[v.slice(4, -1).trim()];
  const m = v?.match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
  if (!m) throw new Error(`${nome} não é uma cor em hexadecimal: ${v}`);
  const h = m[1].length === 3 ? [...m[1]].map((c) => c + c).join("") : m[1];
  return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16));
}

const luz = (rgb) => rgb.map((c) => c / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)).reduce((t, c, i) => t + c * [0.2126, 0.7152, 0.0722][i], 0);
export function razao(a, b) {
  const [x, y] = [luz(a), luz(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

const em = (texto, fundos) => fundos.map((f) => [texto, f]);
const FUNDOS = ["--bg", "--surface", "--surface-2", "--hover"];
export const TEXTO = [
  ...["--text", "--text-2", "--text-3"].flatMap((t) => em(t, FUNDOS)),
  ...em("--text", ["--selected", "--accent-bg"]), ...em("--text-2", ["--selected"]),
  ...["success", "warning", "danger", "info"].flatMap((s) => em(`--${s}`, [`--${s}-bg`, "--surface", "--bg"])),
  ...em("--accent-text", ["--surface", "--bg", "--accent-bg", "--surface-2"]),
  ["--on-accent", "--accent"], ["--on-accent", "--accent-forte"], ["--on-accent", "--accent-hover"],
  ["--on-sel", "--sel"], ["--on-aba-sel", "--aba-sel"],
  ...em("--th-fg", ["--surface-2", "--surface"]), ...em("--moeda-fg", ["--surface", "--bg"]),
  ["--chip-fg", "--surface"], ["--pill-fg", "--surface"], ...em("--busca-fg", ["--surface", "--bg"]),
  ["--c1", "--c1-bg"], ["--c3", "--c3-bg"],
];
export const CONTORNO = [
  // contra o fundo do próprio controle; contra o `--bg` o mesmo contorno fica em 2,96:1 (o controle tem preenchimento `--surface`)
  ...em("--border-strong", ["--surface", "--surface-2"]),
  ...em("--accent", ["--bg", "--surface", "--surface-2"]), // anel de foco
  ...em("--sel", ["--bg", "--surface", "--surface-2"]),
  ...["--c1", "--c2", "--c3", "--c4"].map((c) => [c, "--surface"]), // séries de gráfico
];

// O tema escuro não mudou (pedido do Rafael): estes pares já eram assim e ficam registrados com o valor medido hoje, para não piorarem.
// Hoje: o branco sobre o laranja do botão principal do escuro (3,37) e sobre o do hover (2,68).
export const ESCURO_CONHECIDO = { "--on-accent --accent": 3.3, "--on-accent --accent-hover": 2.6 };

export function medir(css) {
  const { claro, escuro } = tokens(css);
  const linhas = [];
  for (const [tema, mapa] of [["claro", claro], ["escuro", escuro]]) {
    for (const [a, b] of TEXTO) linhas.push({ tema, a, b, minimo: 4.5, razao: razao(cor(mapa, a), cor(mapa, b)) });
    if (tema === "claro") for (const [a, b] of CONTORNO) linhas.push({ tema, a, b, minimo: 3, razao: razao(cor(mapa, a), cor(mapa, b)) });
  }
  return linhas;
}

export const reprovados = (linhas) => linhas.filter((l) => l.razao < (l.tema === "escuro" ? (ESCURO_CONHECIDO[`${l.a} ${l.b}`] ?? l.minimo) : l.minimo));

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const linhas = medir(readFileSync(CSS, "utf8"));
  for (const l of linhas) console.log(`${l.tema.padEnd(6)} ${l.a.padEnd(14)} ${l.b.padEnd(14)} ${l.razao.toFixed(2)} (>= ${l.minimo})${l.razao < l.minimo ? "  <<<" : ""}`);
  console.log(`${linhas.length} pares, ${reprovados(linhas).length} reprovados`);
}
