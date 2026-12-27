import { createHash } from "node:crypto";
import { mkdir, rename, rm, writeFile } from "node:fs/promises";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";

// o .wasm do leitor de código (zxing-wasm) não está nas `exports` do pacote: o alias o expõe ao `import ...?url` de pages/campo/detector-wasm.ts
const zxingWasm = join(dirname(createRequire(import.meta.url).resolve("zxing-wasm/reader")), "..", "..", "reader", "zxing_reader.wasm");

const api = process.env.NITROUS_API_URL ?? "http://localhost:8080";

/**
 * Service worker do Modo vendedor (LX-00a), escrito à mão em `src/sw/sw.template.js`: o plugin só preenche a lista de pré-cache
 * (index.html, o chunk de entrada com o que ele importa, os chunks de `pages/campo/*` e da casca do celular com o que eles
 * importam, CSS e fontes)
 * e emite `/sw.js`. Sem Workbox: o PLANO.md não prevê, e a lista de regras é curta (veja o cabeçalho do modelo).
 */
// CEL-01: a barra do celular e a folha de lojas vêm de `import()`; sem elas no pré-cache o vendedor sem sinal ficaria sem a barra.
const doCampo = (id: string) => /\/src\/(pages\/campo\/|shell\/celular\/|shell\/GradeLojas\.tsx$)/.test(id.replaceAll("\\", "/"));

function swCampo(): Plugin {
  return {
    name: "nitrous-sw-campo",
    apply: "build",
    enforce: "post",
    generateBundle(_, bundle) {
      const arquivos = new Set<string>(["/index.html"]);
      const visitados = new Set<string>();
      const puxar = (nome: string) => {
        if (visitados.has(nome)) return;
        visitados.add(nome);
        const o = bundle[nome];
        if (!o || o.type !== "chunk") return;
        arquivos.add("/" + o.fileName);
        for (const css of o.viteMetadata?.importedCss ?? []) arquivos.add("/" + css);
        for (const dep of o.imports) puxar(dep);
      };
      for (const o of Object.values(bundle)) {
        if (o.type === "chunk" && (o.isEntry || o.moduleIds.some(doCampo))) puxar(o.fileName);
        if (o.type === "asset" && /\.woff2$/.test(o.fileName)) arquivos.add("/" + o.fileName);
      }
      const lista = [...arquivos].sort();
      // o que o index.html aponta e o manifesto também entram: o app precisa abrir instalado e sem rede
      lista.push("/manifest.webmanifest", "/favicon.svg", "/icone-192.png");
      const versao = createHash("sha1").update(lista.join("|")).update(Object.values(bundle).filter((o) => o.type === "chunk").map((o) => o.fileName).sort().join("|")).digest("hex").slice(0, 12);
      const fonte = readFileSync(new URL("./src/sw/sw.template.js", import.meta.url), "utf8").replace("const ARQUIVOS = __PRECACHE__;", `const ARQUIVOS = ${JSON.stringify(lista)};`).replace('const VERSAO = "__VERSAO__";', `const VERSAO = "${versao}";`);
      this.emitFile({ type: "asset", fileName: "sw.js", source: fonte });
    },
  };
}

/**
 * Ícones Phosphor: cada ícone traz as 6 variantes (thin, light, regular, bold, fill, duotone) e o tree-shaking só descarta
 * ícones inteiros. O app usa só regular, bold e fill (I-20); o plugin tira as demais dos módulos `dist/defs/*` no build,
 * o que enxuga o bundle inicial e todos os chunks de tela. Se um dia o app usar outra variante, acrescente-a aqui.
 */
const pesosPhosphorNaoUsados = ["thin", "light", "duotone"];
function phosphorEnxuto(): Plugin {
  const reMapa = new RegExp(`\\n  \\[\\n    "(?:${pesosPhosphorNaoUsados.join("|")})",[\\s\\S]*?\\n  \\],?(?=\\n)`, "g");
  return {
    name: "nitrous-phosphor-enxuto",
    apply: "build",
    enforce: "pre",
    transform(code, id) {
      if (!/@phosphor-icons\/react\/dist\/defs\/[^/]+\.es\.js$/.test(id.replaceAll("\\", "/"))) return null;
      return { code: code.replace(reMapa, ""), map: null };
    },
  };
}

/**
 * QUAL-22: mapa chunk → módulo de entrada, gravado junto dos mapas de fonte (`dist-sentry/chunks-entradas.json`), fora do que o
 * servidor publica. O `check-bundle.mjs` classifica o chunk pelo caminho do módulo (`src/pages/fiscal/Auxiliares.tsx`), e não pelo
 * nome do arquivo, que o Vite repete entre pastas (`Form`, `Auxiliares`, `Configuracoes`, `Rota`).
 * `entrada` é o módulo que o `import()` da rota aponta (`facadeModuleId`); chunk compartilhado, sem fachada, fica com `entrada: null`
 * e a lista `modulos` (os 5 maiores). Módulo de biblioteca vira `node_modules/<caminho dentro dele>`.
 */
type SaidaChunk = { type: string; fileName: string; facadeModuleId?: string | null; modules?: Record<string, { renderedLength: number }> };
function entradasDosChunks(bundle: Record<string, SaidaChunk>, raiz: string) {
  const relativo = (id: string) => {
    const limpo = id.replaceAll("\\", "/").replace(/\?.*$/, "");
    const lib = limpo.lastIndexOf("/node_modules/");
    return lib >= 0 ? "node_modules/" + limpo.slice(lib + "/node_modules/".length) : limpo.replace(raiz, "");
  };
  const mapa: Record<string, { entrada: string | null; modulos: string[] }> = {};
  for (const o of Object.values(bundle)) {
    if (o.type !== "chunk") continue;
    const modulos = Object.entries(o.modules ?? {}).sort((x, y) => y[1].renderedLength - x[1].renderedLength).slice(0, 5).map(([id]) => relativo(id));
    mapa[o.fileName] = { entrada: o.facadeModuleId ? relativo(o.facadeModuleId) : null, modulos };
  }
  return mapa;
}

/**
 * BND-03: a cada `import()`, o Vite guarda no chunk de entrada a lista do que pré-carregar. Os arquivos que o index.html já carrega
 * (o fecho estático da entrada e o CSS dele) sempre estão na página antes de qualquer `import()`, então listá-los só engorda o JS
 * inicial. O resto da lista (o que o pedaço da tela usa de verdade) continua igual, sem cascata de pedidos.
 */
const jaCarregados = new Set<string>();
/** O que a casca já trouxe: os `import()` de `telas-app` acontecem depois dela, então o JS dela não precisa ser listado de novo. */
const jaComACasca = new Set<string>();
function preCargaSemRepetir(): Plugin {
  return {
    name: "nitrous-pre-carga-sem-repetir",
    apply: "build",
    generateBundle: {
      order: "pre",
      handler(_, bundle) {
        jaCarregados.clear();
        jaComACasca.clear();
        // CSS da casca fica de fora do conjunto dela: sem a pré-carga, a folha não entraria na página
        const puxar = (nome: string, em: Set<string>, comCss: boolean) => {
          const o = bundle[nome];
          if (!o || o.type !== "chunk" || em.has(nome)) return;
          em.add(nome);
          if (comCss) for (const css of o.viteMetadata?.importedCss ?? []) em.add(css);
          o.imports.forEach((i) => puxar(i, em, comCss));
        };
        for (const o of Object.values(bundle)) {
          if (o.type !== "chunk") continue;
          if (o.isEntry) puxar(o.fileName, jaCarregados, true);
          if (o.facadeModuleId?.replaceAll("\\", "/").endsWith("/src/shell/Shell.tsx")) puxar(o.fileName, jaComACasca, false);
        }
      },
    },
  };
}
const dependenciasDaPreCarga = (_: string, deps: string[], { hostId, hostType }: { hostId: string; hostType: "js" | "html" }) => {
  if (hostType !== "js") return deps;
  const daCasca = /(^|\/)telas-app-[^/]+\.js$/.test(hostId);
  return deps.filter((d) => !jaCarregados.has(d) && !(daCasca && jaComACasca.has(d)));
};

/**
 * BND-03: dois grupos fixos de pedaços.
 * - `libs` e `base`: tudo o que a entrada importa de forma estática, bibliotecas num arquivo (muda pouco, fica no cache entre
 *   publicações) e o nosso código no outro. Sem os grupos, o empacotador podia espalhar `ui`, `format` e `datas` em
 *   arquivos soltos por causa de um `import` numa tela sem relação (25 arquivos e +4 KB no JS inicial, visto no SESSAO-CAMPO-2).
 * - `icones-casca`: os ícones que a casca, a gaveta e o Painel usam e que nenhuma tela pública nem o Modo vendedor usa. Um arquivo
 *   comprime melhor que dezenas de arquivos de 500 bytes, sem pesar para quem não abre a casca. A casca do celular
 *   (`shell/celular/`) também é casca: o uso dela não conta como «de fora», senão um ícone repetido sairia do arquivo até no computador.
 */
const bibliotecasDaBase = /node_modules\/(react|react-dom|scheduler|@tanstack\/[^/]+|openapi-fetch|use-sync-external-store)\//;
const iconeDe = (id: string) => id.replaceAll("\\", "/").match(/@phosphor-icons\/react\/dist\/(?:defs|csr)\/(\w+)\.es\.js$/)?.[1];
const daBibliotecaDeIcones = (id: string) => id.replaceAll("\\", "/").includes("@phosphor-icons/react/dist/lib/");
const gruposBase = new Set<string>();
const iconesDaBase = new Set<string>();
const iconesDaCasca = new Set<string>();
const iconesDoCelular = new Set<string>();
function pedacosEstaveis(): Plugin {
  const aqui = (caminho: string) => fileURLToPath(new URL(caminho, import.meta.url)).replaceAll("\\", "/");
  return {
    name: "nitrous-pedacos-estaveis",
    apply: "build",
    buildEnd() {
      const info = (id: string) => this.getModuleInfo(id);
      // arquivo renomeado: sem esta conferência o conjunto dele ficaria vazio em silêncio (tela pública baixando os ícones da casca)
      for (const raiz of ["router.tsx", "shell/Shell.tsx", "shell/Gaveta.tsx", "painel/Painel.tsx"]) {
        if (!info(aqui(`./src/${raiz}`))) this.error(`pedacosEstaveis: não achei src/${raiz}; atualize o vite.config.ts`);
      }
      // as fontes (@fontsource) entram pelo CSS: separá-las do resto trocaria a ordem das folhas
      const nosso = (id: string) => !id.includes("node_modules") || id.endsWith(".css") || bibliotecasDaBase.test(id.replaceAll("\\", "/"));
      // `dinamicos`: segue também os `import()`, para saber tudo o que as telas de fora da casca podem usar
      const fecho = (raizes: readonly string[], dinamicos = false, pula?: RegExp) => {
        const vistos = new Set<string>();
        const ir = (id: string) => {
          if (vistos.has(id) || !nosso(id) || pula?.test(id.replaceAll("\\", "/"))) return;
          vistos.add(id);
          const m = info(id);
          m?.importedIds.forEach(ir);
          if (dinamicos) m?.dynamicallyImportedIds.forEach(ir);
        };
        raizes.forEach(ir);
        return vistos;
      };
      const icones = (ids: Set<string>) => {
        const nomes = new Set<string>();
        for (const id of ids) {
          for (const m of (info(id)?.code ?? "").matchAll(/import\s*\{([^}]*)\}\s*from\s*["']@phosphor-icons\/react["']/g)) {
            for (const parte of m[1].split(",")) {
              const nome = parte.trim().split(/\s+as\s+/)[0].replace(/Icon$/, "");
              if (nome) nomes.add(nome);
            }
          }
        }
        return nomes;
      };
      const entrada = fecho([aqui("./index.html")]);
      const fora = fecho((info(aqui("./src/router.tsx"))?.dynamicallyImportedIds ?? []).filter((id) => !/\/(shell\/Shell\.tsx|telas-app\.ts)$/.test(id)), true, /\/src\/shell\/celular\//);
      const casca = fecho(["./src/shell/Shell.tsx", "./src/shell/Gaveta.tsx", "./src/painel/Painel.tsx"].map(aqui));
      gruposBase.clear();
      iconesDaBase.clear();
      iconesDaCasca.clear();
      iconesDoCelular.clear();
      // a própria entrada fica fora do grupo: dentro dele o Vite não escreve o <script> no index.html
      entrada.forEach((id) => {
        if (!/\/(index\.html|src\/main\.tsx)$/.test(id)) gruposBase.add(id);
      });
      icones(entrada).forEach((n) => iconesDaBase.add(n));
      const deFora = icones(fora);
      for (const n of icones(casca)) if (!iconesDaBase.has(n) && !deFora.has(n)) iconesDaCasca.add(n);
      // o que só a casca do celular desenha na primeira tela vai num arquivo só, que computador e tablet não baixam
      for (const n of icones(fecho([aqui("./src/shell/celular/CascaCelular.tsx")]))) if (!iconesDaBase.has(n) && !deFora.has(n) && !iconesDaCasca.has(n)) iconesDoCelular.add(n);
      if (!entrada.has(aqui("./src/ui/ui.tsx")) || iconesDaCasca.size === 0) this.error("pedacosEstaveis: não achei os módulos da base ou os ícones da casca");
    },
  };
}
const grupos = {
  includeDependenciesRecursively: false,
  groups: [
    { name: "libs", priority: 3, test: (id: string) => (id.includes("node_modules") && !id.endsWith(".css") && gruposBase.has(id)) || daBibliotecaDeIcones(id) || iconesDaBase.has(iconeDe(id) ?? "") },
    { name: "base", priority: 2, test: (id: string) => gruposBase.has(id) },
    { name: "icones-casca", priority: 1, test: (id: string) => iconesDaCasca.has(iconeDe(id) ?? "") },
    { name: "icones-celular", priority: 1, test: (id: string) => iconesDoCelular.has(iconeDe(id) ?? "") },
  ],
};

// Guarda os mapas fora da raiz pública, inclusive nos builds locais, e o mapa de entradas dos chunks (QUAL-22).
function mapasPrivados(): Plugin {
  return {
    name: "nitrous-mapas-privados",
    apply: "build",
    async writeBundle({ dir }, bundle) {
      if (!dir) return;
      const destino = dir + "-sentry";
      await rm(destino, { recursive: true, force: true });
      await mkdir(destino, { recursive: true });
      const raiz = dirname(fileURLToPath(import.meta.url)).replaceAll("\\", "/") + "/";
      await writeFile(join(destino, "chunks-entradas.json"), JSON.stringify(entradasDosChunks(bundle as Record<string, SaidaChunk>, raiz), null, 1) + "\n");
      for (const nome of Object.keys(bundle)) {
        if (!nome.endsWith(".map")) continue;
        const arquivo = join(destino, nome);
        await mkdir(dirname(arquivo), { recursive: true });
        await rename(join(dir, nome), arquivo);
      }
    },
  };
}

/**
 * A-01 Tamanho da tela: o `zoom` do <html> multiplica também vh/vw (50vh vira 50vh × zoom na tela). Aqui `Nvh` vira `calc(N * var(--vh))`,
 * com `--vh: calc(1vh / var(--z))` em styles.css; em 100% o resultado é o mesmo número. Vale para todo CSS do app, inclusive o futuro.
 */
function unidadesDeJanela(): { postcssPlugin: string; Declaration: (d: { prop: string; value: string }) => void } {
  const re = /(-?\d*\.?\d+)(dvh|svh|lvh|vh|dvw|svw|lvw|vw)\b/g;
  return {
    postcssPlugin: "nitrous-unidades-de-janela",
    Declaration(d) {
      if (/^--(d|s|l)?v[hw]$/.test(d.prop) || !re.test(d.value)) return;
      re.lastIndex = 0;
      d.value = d.value.replace(re, (_, n: string, u: string) => `calc(${n} * var(--${u}))`);
    },
  };
}
unidadesDeJanela.postcss = true;

export default defineConfig({
  css: { postcss: { plugins: [unidadesDeJanela()] } },
  plugins: [phosphorEnxuto(), react(), pedacosEstaveis(), preCargaSemRepetir(), swCampo(), mapasPrivados()],
  resolve: { alias: [{ find: /^zxing-reader\.wasm/, replacement: zxingWasm.replaceAll("\\", "/") }] },
  server: { port: 5173, strictPort: true, proxy: { "/v1": api, "/mcp": api } },
  preview: { port: 5173, strictPort: true, proxy: { "/v1": api, "/mcp": api } },
  build: { target: "es2022", sourcemap: "hidden", modulePreload: { resolveDependencies: dependenciasDaPreCarga }, rolldownOptions: { output: { codeSplitting: grupos } } },
});
