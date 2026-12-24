#!/usr/bin/env node
// Guarda do QUAL-48: campo novo no catálogo do aparelho sem subir o `ESQUEMA_CATALOGO` (apps/web/src/lib/offline/catalogo.ts).
// O delta do catálogo só reenvia o que mudou: campo novo no item sem subir o número deixa o aparelho com o item sem o campo até o
// item mudar (UX-57 criou o número; o ROB-96 o subiu para 3 pelo mesmo motivo). Lê o packages/api-client/openapi.json COMMITADO e
// compara os nomes de propriedade de CampoItem, CampoVariacao e CampoEmbalagem, e dos schemas que eles referenciam (PrecoTabelaVenda…), com a entrada do número atual em
// apps/web/src/lib/offline/esquema-catalogo.json (número -> { schema: [campos ordenados] }). Reprova quando:
//   (1) o JSON não tem a entrada do número atual;
//   (2) os campos reais diferem dos da entrada (campo novo ou removido sem subir o número);
//   (3) a entrada do número é igual à anterior (subiu o número sem mudar nada);
//   (4) o JSON tem entrada acima do número (a entrada veio sem o número subir).
// Exceção do (3): a regra de QUEM recebe cada item muda no servidor sem campo novo e o delta não reenvia o item (CAMPO-01): a entrada nova
// repete os campos e traz `"_resync": "<motivo>"`. Sem o motivo escrito, continua reprovando.
// Campos que só existem para quem tem a permissão (`custo`) entram: o cache os descarta em `semCusto`, mas o formato muda do mesmo jeito.
// Como consertar um campo novo: suba ESQUEMA_CATALOGO em catalogo.ts (e a nota acima dele), acrescente a entrada N+1 no JSON
// (rode `node scripts/check-esquema-catalogo.mjs --imprimir` para ver os campos de hoje) e rode pnpm gen:api.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { imprimir } from "./lib/teto.mjs";

/** Os schemas de onde o cache do aparelho parte; os que eles referenciam (`precos`, `embalagens`, `variacoes`…) entram junto. */
export const SCHEMAS = ["CampoItem", "CampoVariacao", "CampoEmbalagem"];
const PROFUNDIDADE = 5;
const JSON_REL = join("apps", "web", "src", "lib", "offline", "esquema-catalogo.json");
const CATALOGO_REL = join("apps", "web", "src", "lib", "offline", "catalogo.ts");

const refsDe = (x, achadas = new Set()) => {
  if (!x || typeof x !== "object") return achadas;
  if (typeof x.$ref === "string") achadas.add(x.$ref.split("/").pop());
  for (const v of Object.values(x)) refsDe(v, achadas);
  return achadas;
};

/**
 * Os campos de hoje: { schema: [nomes ordenados] } dos 3 schemas e de tudo que eles alcançam por `$ref` (até PROFUNDIDADE níveis; ciclo não trava).
 * Schema alcançado entra na comparação como os demais: campo novo num objeto aninhado também fica sem chegar ao aparelho pelo delta.
 * Atenção: um schema compartilhado com outras telas (hoje `PrecoTabelaVenda`) entra do mesmo jeito; mexer nele fora do catálogo também pede subir o número uma vez.
 * Schema raiz ausente do OpenAPI vira lista vazia (a diferença aparece na comparação).
 */
export function camposReais(openapi) {
  const S = openapi.components?.schemas ?? {};
  const achados = new Set(SCHEMAS);
  let fronteira = [...SCHEMAS];
  for (let nivel = 0; nivel < PROFUNDIDADE && fronteira.length; nivel++) {
    const proxima = [];
    for (const n of fronteira) {
      for (const r of refsDe(S[n])) if (S[r] && !achados.has(r)) { achados.add(r); proxima.push(r); }
    }
    fronteira = proxima;
  }
  const extras = [...achados].filter((n) => !SCHEMAS.includes(n)).sort();
  return Object.fromEntries([...SCHEMAS, ...extras].map((n) => [n, Object.keys(S[n]?.properties ?? {}).sort()]));
}

/** O número do `export const ESQUEMA_CATALOGO = N` em catalogo.ts; null se não achar. */
export function numeroAtual(fonte) {
  const m = /export\s+const\s+ESQUEMA_CATALOGO\s*=\s*(\d+)/.exec(fonte);
  return m ? Number(m[1]) : null;
}

const igual = (a, b) => JSON.stringify(a) === JSON.stringify(b);
/** Chaves em ordem alfabética, para comparar sem depender da ordem em que o JSON foi escrito. */
const ordenado = (o = {}) => Object.fromEntries(Object.keys(o).sort().map((k) => [k, o[k]]));
const diferenca = (real, esperado) => {
  const partes = [];
  for (const n of [...new Set([...Object.keys(real), ...Object.keys(esperado)])].sort()) {
    if (!(n in esperado)) { partes.push(`${n} entrou no catálogo`); continue; }
    if (!(n in real)) { partes.push(`${n} saiu do catálogo`); continue; }
    const novos = real[n].filter((c) => !esperado[n].includes(c));
    const sumidos = esperado[n].filter((c) => !real[n].includes(c));
    if (novos.length) partes.push(`${n} ganhou ${novos.join(", ")}`);
    if (sumidos.length) partes.push(`${n} perdeu ${sumidos.join(", ")}`);
  }
  return partes.join("; ") || "só a ordem dos campos no JSON difere: deixe-os em ordem alfabética";
};

/** Confere os campos reais contra o JSON de esquemas e o número; devolve { erros, avisos }. */
export function analisar(openapi, esquemas, numero) {
  const erros = [];
  if (numero == null) return { erros: ["catalogo.ts: não achei `export const ESQUEMA_CATALOGO = N`."], avisos: [] };
  const real = ordenado(camposReais(openapi));
  const semMotivo = (e) => e && Object.fromEntries(Object.entries(e).filter(([k]) => k !== "_resync"));
  const motivo = esquemas[String(numero)]?._resync;
  const entrada = semMotivo(esquemas[String(numero)]);
  if (!entrada) {
    erros.push(`esquema-catalogo.json não tem a entrada «${numero}» (o ESQUEMA_CATALOGO atual). Acrescente-a com os campos de hoje (node scripts/check-esquema-catalogo.mjs --imprimir).`);
  } else if (!igual(real, ordenado(entrada))) {
    erros.push(`Os campos do catálogo mudaram e o ESQUEMA_CATALOGO continua em ${numero} (${diferenca(real, entrada)}): o delta só reenvia o que mudou, e o aparelho ficaria com o item sem o campo. Suba ESQUEMA_CATALOGO em catalogo.ts e acrescente a entrada ${numero + 1} em esquema-catalogo.json.`);
  }
  const anterior = semMotivo(esquemas[String(numero - 1)]);
  if (entrada && anterior && !(typeof motivo === "string" && motivo.trim()) && igual(ordenado(entrada), ordenado(anterior))) {
    erros.push(`A entrada «${numero}» de esquema-catalogo.json é igual à «${numero - 1}»: o número subiu sem mudar campo nenhum (todo aparelho baixaria o catálogo inteiro à toa). Volte o ESQUEMA_CATALOGO ou ponha o campo novo na entrada.`);
  }
  for (const k of Object.keys(esquemas)) {
    if (Number(k) > numero) erros.push(`esquema-catalogo.json tem a entrada «${k}», acima do ESQUEMA_CATALOGO (${numero}): suba o número em catalogo.ts ou tire a entrada.`);
  }
  return { erros, avisos: [] };
}

/** Confere o repositório em `raiz`. */
export function verificar(raiz, openapi = JSON.parse(readFileSync(join(raiz, "packages", "api-client", "openapi.json"), "utf8"))) {
  const esquemas = JSON.parse(readFileSync(join(raiz, JSON_REL), "utf8"));
  return analisar(openapi, esquemas, numeroAtual(readFileSync(join(raiz, CATALOGO_REL), "utf8")));
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  if (process.argv.includes("--imprimir")) {
    console.log(JSON.stringify(camposReais(JSON.parse(readFileSync(join(raiz, "packages", "api-client", "openapi.json"), "utf8"))), null, 2));
    process.exit(0);
  }
  const resultado = verificar(raiz);
  if (imprimir(resultado)) process.exit(1);
  console.log("check-esquema-catalogo: ok (os campos do catálogo batem com o ESQUEMA_CATALOGO)");
}
