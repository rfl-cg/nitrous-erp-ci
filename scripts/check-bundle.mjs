// Confere o orçamento de JS da web depois do `vite build`. Duas conferências:
// 1) JS inicial (PLANO.md: ≤ 170 KB gzip): tudo o que o index.html carrega de forma estática, ou seja,
//    <script type="module"> e <link rel="modulepreload"> (o chunk de entrada e os de bibliotecas que o Vite separa).
// 2) BND-02, teto por chunk de rota (os que o index.html NÃO carrega): imprime os 10 maiores e compara cada um
//    com o teto do seu grupo em scripts/bundle-tetos.json (comum, grafico, mapa, assistente).
//    Grupo do chunk, de forma determinística e na ordem do arquivo de tetos (o primeiro que casar vence, `comum` é o padrão):
//      - `conteudo`: o texto do chunk contém uma das cadeias (ex.: "maplibregl" => mapa-lib);
//      - `caminhos` (QUAL-22): o módulo de ENTRADA do chunk (`src/pages/fiscal/Auxiliares.tsx`) casa inteiro com uma das expressões
//        regulares. O nome do arquivo não serve: o Vite repete `Auxiliares`, `Form`, `Configuracoes` e `Rota` entre pastas. A entrada
//        vem do mapa privado que o `vite build` grava em `<dist>-sentry/chunks-entradas.json` (fora do que o servidor publica);
//        chunk compartilhado, sem fachada, é classificado pelos 5 maiores módulos dele. Sem o mapa, ou com chunk fora dele, reprova.
//    Os tetos só podem DESCER (medição + 10%); chunk acima do teto entra em `excecoes` com o número atual e o motivo.
//    Passar do teto reprova (QUAL-22 tirou o modo aviso BND_TETOS_AVISO).
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { gzipSync } from "node:zlib";
import { join, basename } from "node:path";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

/** Arquivos JS que o index.html carrega de forma estática (script module + modulepreload), relativos ao dist. */
export function jsIniciais(html) {
  const arquivos = new Set();
  for (const tag of html.match(/<(script|link)\b[^>]*>/gi) ?? []) {
    const ehScript = /^<script\b/i.test(tag) && /\btype\s*=\s*["']?module["']?/i.test(tag);
    const ehPreload = /^<link\b/i.test(tag) && /\brel\s*=\s*["']?modulepreload["']?/i.test(tag);
    if (!ehScript && !ehPreload) continue;
    const alvo = tag.match(/\b(?:src|href)\s*=\s*["']?([^"'\s>]+)/i)?.[1];
    if (alvo && /\.js(\?|$)/.test(alvo) && !/^https?:\/\//.test(alvo)) arquivos.add(alvo.replace(/^\//, "").replace(/\?.*$/, ""));
  }
  return arquivos;
}

/** Nome do chunk sem o hash do Vite: "assets/Painel-BiSN_0na.js" => "Painel". */
export function nomeDoChunk(arquivo) {
  return basename(arquivo).replace(/\.js$/, "").replace(/-[A-Za-z0-9_-]{8}$/, "");
}

/** Lê o mapa privado chunk → entrada que o `vite build` grava ao lado do dist (`<dist>-sentry/chunks-entradas.json`). `null` se não existe. */
export function lerMapaDeEntradas(dist, caminho = `${dist.replace(/[\\/]+$/, "")}-sentry/chunks-entradas.json`) {
  return existsSync(caminho) ? JSON.parse(readFileSync(caminho, "utf8")) : null;
}

/** `info` = {entrada, modulos} do mapa. Com fachada vale só a entrada; sem ela, qualquer um dos maiores módulos do chunk. */
function casaCaminho(def, info) {
  const alvos = info?.entrada ? [info.entrada] : (info?.modulos ?? []);
  return (def.caminhos ?? []).some((re) => alvos.some((a) => new RegExp(`^(?:${re})$`).test(a)));
}

/** Grupo do chunk (veja a regra no topo). `tetos.grupos` é um objeto {grupo: {teto_kb, caminhos?, conteudo?}}. */
export function grupoDoChunk(texto, info, tetos) {
  for (const [grupo, def] of Object.entries(tetos.grupos)) {
    if ((def.conteudo ?? []).some((c) => texto.includes(c))) return grupo;
    if (casaCaminho(def, info)) return grupo;
  }
  return "comum";
}

/**
 * Mede os chunks de rota (os .js do dist/assets que o index.html não carrega) e confere os tetos.
 * `mapa` é o conteúdo de chunks-entradas.json. Devolve também os chunks que o mapa não conhece (`semMapa`) em `medidas.semMapa`.
 */
export function medirChunksDeRota(dist, iniciais, tetos, mapa) {
  const dir = join(dist, "assets");
  const medidas = [];
  medidas.semMapa = [];
  for (const f of existsSync(dir) ? readdirSync(dir).sort() : []) {
    const rel = `assets/${f}`;
    if (!f.endsWith(".js") || iniciais.has(rel)) continue;
    const buf = readFileSync(join(dir, f));
    if (!mapa?.[rel]) medidas.semMapa.push(rel);
    const grupo = grupoDoChunk(buf.toString("utf8"), mapa?.[rel], tetos);
    const excecao = tetos.excecoes?.[f] ?? tetos.excecoes?.[nomeDoChunk(rel)];
    const tetoKb = excecao?.teto_kb ?? tetos.grupos[grupo].teto_kb;
    const gz = gzipSync(buf).length;
    medidas.push({ arquivo: rel, grupo, entrada: mapa?.[rel]?.entrada ?? null, gz, tetoKb, excecao: Boolean(excecao), acima: gz > tetoKb * 1024 });
  }
  return medidas.sort((a, b) => b.gz - a.gz);
}

/** Problemas se o teto SUBIU em relação à base: teto de grupo maior, exceção nova ou com teto maior. Lista vazia = ok. */
export function verificarSoDesce(base, atual) {
  const problemas = [];
  for (const [g, def] of Object.entries(atual.grupos ?? {})) {
    const antes = base.grupos?.[g]?.teto_kb;
    if (antes !== undefined && def.teto_kb > antes) problemas.push(`teto do grupo ${g} subiu de ${antes} para ${def.teto_kb} KB`);
  }
  for (const [nome, ex] of Object.entries(atual.excecoes ?? {})) {
    const antes = base.excecoes?.[nome];
    if (!antes) problemas.push(`exceção nova: ${nome} (${ex.teto_kb} KB)`);
    else if (ex.teto_kb > antes.teto_kb) problemas.push(`teto da exceção ${nome} subiu de ${antes.teto_kb} para ${ex.teto_kb} KB`);
  }
  return problemas;
}

/**
 * BND-03: os `import()` que o `router.tsx` pode fazer direto (telas públicas, Modo vendedor, contador e a própria casca). Cada `import()`
 * a mais no roteador põe a lista de pré-carga dele no JS inicial: tela da casca vai em `telas-app.ts`, com `tela("Nome")`.
 */
export const IMPORTS_DIRETOS = new Set([
  "./pages/AprovacaoLink",
  "./pages/OAuth",
  "./pages/PortalCliente",
  "./pages/PublicoLead",
  "./pages/PublicoStatus",
  "./pages/SuporteEntrar",
  "./pages/campo/Apresentacao",
  "./pages/campo/Catalogo",
  "./pages/campo/Contagem",
  "./pages/campo/Entregas",
  "./pages/campo/Execucao",
  "./pages/campo/Hoje",
  "./pages/campo/Layout",
  "./pages/campo/MetasCampo",
  "./pages/campo/Oportunidades",
  "./pages/campo/Pedido",
  "./pages/campo/Precos",
  "./pages/campo/Prospeccao",
  "./pages/campo/Rascunhos",
  "./pages/campo/Revisar",
  "./pages/campo/Rota",
  "./pages/campo/Sugestao",
  "./pages/configurar/Configurar",
  "./pages/contador/Portal",
  "./pages/estoque/CotacaoPublica",
  "./pages/estoque/PedidoCompraPublico",
  "./pages/financeiro/ImpressaoLancamento",
  "./pages/fiscal/Danfe",
  "./pages/itens/CatalogoPublico",
  "./pages/marketing/Publico",
  "./pages/vendas/Documento",
  "./pages/vendas/ListaSeparacao",
  "./pages/vendas/PesquisaPublica",
  "./shell/Shell",
  "./telas-app",
  "./ui/NaoEncontrada",
]);

/** Imports estáticos de telas e da casca que o roteador pode ter: o que já faz parte da primeira tela. */
export const IMPORTS_ESTATICOS = new Set(["./pages/Auth", "./pages/RecuperarSenha", "./shell/modo-campo"]);

/** O layout de hoje tem 4 arquivos iniciais; muito acima disso, os pedaços fixos do `vite.config.ts` deixaram de valer. */
export const MAX_ARQUIVOS_INICIAIS = 8;

/** Telas importadas de forma estática no roteador (vão inteiras para o JS inicial) e fora da lista. `import type` não conta. */
export function estaticosForaDaLista(fonte) {
  const re = /^[ \t]*(?:import|export)\s+(?!type\b)(?:[^"';]*?\bfrom\s*)?["'](\.\/(?:pages|painel|shell)\/[^"']+)["']/gm;
  return [...fonte.matchAll(re)].map((m) => m[1]).filter((c) => !IMPORTS_ESTATICOS.has(c));
}

/** Caminhos importados com `import()` no roteador e que não estão na lista acima. */
export function importsForaDaLista(fonte) {
  return [...fonte.matchAll(/\bimport\(\s*["'`]([^"'`]+)["'`]/g)].map((m) => m[1]).filter((c) => !IMPORTS_DIRETOS.has(c));
}

function principal() {
  const dist = process.env.BND_DIST || "apps/web/dist";
  const limite = 170 * 1024;
  const roteador = readFileSync(new URL("../apps/web/src/router.tsx", import.meta.url), "utf8");
  const estaticos = estaticosForaDaLista(roteador);
  if (estaticos.length) {
    console.error(`ERRO: router.tsx importa de forma estática ${estaticos.join(", ")}: a tela inteira vai para o JS inicial. Tela da casca vai em apps/web/src/telas-app.ts e usa tela("Nome").`);
    process.exit(1);
  }
  const fora = importsForaDaLista(roteador);
  if (fora.length) {
    console.error(`ERRO: router.tsx importa direto ${fora.join(", ")}. Tela da casca vai em apps/web/src/telas-app.ts e usa tela("Nome"); tela pública ou do Modo vendedor entra em IMPORTS_DIRETOS (scripts/check-bundle.mjs).`);
    process.exit(1);
  }
  const indice = join(dist, "index.html");
  if (!existsSync(indice)) {
    console.error("Não achei apps/web/dist/index.html. Rode o build antes.");
    process.exit(1);
  }
  const html = readFileSync(indice, "utf8");

  const arquivos = jsIniciais(html);
  if (arquivos.size === 0) {
    console.error("O index.html não carrega nenhum JS (<script type=module> ou modulepreload).");
    process.exit(1);
  }
  if (arquivos.size > MAX_ARQUIVOS_INICIAIS) {
    console.error(`ERRO: o JS inicial tem ${arquivos.size} arquivos (máximo ${MAX_ARQUIVOS_INICIAIS}): os pedaços fixos do vite.config.ts (pedacosEstaveis) deixaram de valer.`);
    process.exit(1);
  }

  let total = 0;
  for (const f of [...arquivos].sort()) {
    const caminho = join(dist, f);
    if (!existsSync(caminho)) {
      console.error(`O index.html aponta para ${f}, que não está no build.`);
      process.exit(1);
    }
    const gz = gzipSync(readFileSync(caminho)).length;
    total += gz;
    console.log(`  ${f}: ${(gz / 1024).toFixed(1)} KB gzip`);
  }
  const kb = (total / 1024).toFixed(1);
  if (total > limite) {
    console.error(`JS inicial com ${kb} KB gzip: passa do limite de 170 KB.`);
    process.exit(1);
  }
  console.log(`JS inicial (${arquivos.size} arquivos): ${kb} KB gzip (limite 170 KB).`);

  // BND-02: teto por chunk de rota.
  const arqTetos = join(fileURLToPath(new URL(".", import.meta.url)), "bundle-tetos.json");
  const tetos = JSON.parse(readFileSync(arqTetos, "utf8"));
  const mapa = lerMapaDeEntradas(dist);
  if (!mapa) {
    console.error(`Não achei o mapa de entradas dos chunks (${dist}-sentry/chunks-entradas.json): o \`vite build\` o grava. Rode o build antes.`);
    process.exit(1);
  }
  const medidas = medirChunksDeRota(dist, arquivos, tetos, mapa);
  if (medidas.semMapa?.length) {
    console.error(`ERRO: o mapa de entradas não conhece ${medidas.semMapa.length} chunk(s) (${medidas.semMapa.slice(0, 3).join(", ")}...): mapa velho; rode o build de novo.`);
    process.exit(1);
  }
  console.log(`\nChunks de rota: ${medidas.length}. Os 10 maiores (gzip):`);
  for (const m of medidas.slice(0, 10)) {
    console.log(`  ${basename(m.arquivo)}: ${(m.gz / 1024).toFixed(1)} KB (grupo ${m.grupo}, teto ${m.tetoKb} KB${m.excecao ? ", exceção" : ""})${m.acima ? "  <== PASSOU" : ""}`);
  }
  for (const m of medidas) {
    if (!/Auxiliares-/.test(m.arquivo) || m.gz < 25000) continue;
    const c = readFileSync(join(dist, m.arquivo), "utf8");
    console.log(`DUMP|${basename(m.arquivo)}|gz ${m.gz}|bruto ${c.length}|entrada ${m.entrada}`);
    for (const i of c.match(/import\s*(\{[^}]*\}\s*from\s*)?"[^"]+";?/g) ?? []) console.log(`DUMPI|${i}`);
    for (const d of c.match(/__vite__mapDeps[^\n]{0,4000}?\]\)/g) ?? []) console.log(`DUMPD|${d.slice(0, 3000)}`);
    console.log(`DUMPX|${(c.match(/import\("\.\/[^"]+"\)/g) ?? []).join(" ")}`);
  }
  // Informativo: o que toda sessão baixa (JS inicial + Sentry, que carrega depois do ocioso quando há DSN).
  const sentry = medidas.find((m) => nomeDoChunk(m.arquivo) === "sentry");
  if (sentry) console.log(`Carregado em toda sessão (inicial + sentry): ${((total + sentry.gz) / 1024).toFixed(1)} KB gzip.`);
  // Chunk grande que caiu em `comum` sem exceção: provavelmente falta classificar (nomes/conteudo no arquivo de tetos).
  for (const m of medidas.filter((x) => x.grupo === "comum" && !x.excecao && x.gz > 15 * 1024 && nomeDoChunk(x.arquivo) !== "icones-casca")) {
    console.warn(`AVISO: ${basename(m.arquivo)} (${m.entrada ?? "sem entrada"}) tem ${(m.gz / 1024).toFixed(1)} KB gzip e não está em nenhum grupo específico (cai em comum). Classifique em scripts/bundle-tetos.json (\`caminhos\`).`);
  }
  // Os tetos só podem descer: compara com a base (BASE_REF, ex. origin/main), se o arquivo existir lá.
  if (process.env.BASE_REF) {
    let base = null;
    try {
      base = JSON.parse(execFileSync("git", ["show", `${process.env.BASE_REF}:scripts/bundle-tetos.json`], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }));
    } catch {
      console.log(`bundle-tetos.json não existe em ${process.env.BASE_REF}: sem comparação de «só desce».`);
    }
    const subiu = base ? verificarSoDesce(base, tetos) : [];
    for (const p of subiu) console.error(`ERRO: ${p}. Os tetos só podem descer.`);
    if (subiu.length) process.exit(1);
  }
  const acima = medidas.filter((m) => m.acima);
  if (acima.length) {
    for (const m of acima) {
      console.error(`ERRO: ${basename(m.arquivo)} (${m.grupo}) com ${(m.gz / 1024).toFixed(1)} KB gzip passa do teto de ${m.tetoKb} KB. Divida a tela em chunks menores; só mude o teto em scripts/bundle-tetos.json com motivo.`);
    }
    process.exit(1);
  } else console.log("Todos os chunks de rota dentro do teto do grupo.");
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) principal();
