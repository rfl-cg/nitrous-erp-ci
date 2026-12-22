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
 * (index.html, o chunk de entrada com o que ele importa, os chunks de `pages/campo/*` com o que eles importam, CSS e fontes)
 * e emite `/sw.js`. Sem Workbox: o PLANO.md não prevê, e a lista de regras é curta (veja o cabeçalho do modelo).
 */
const doCampo = (id: string) => id.replaceAll("\\", "/").includes("/src/pages/campo/");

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
function preCargaSemRepetir(): Plugin {
  return {
    name: "nitrous-pre-carga-sem-repetir",
    apply: "build",
    generateBundle: {
      order: "pre",
      handler(_, bundle) {
        jaCarregados.clear();
        const puxar = (nome: string) => {
          const o = bundle[nome];
          if (!o || o.type !== "chunk" || jaCarregados.has(nome)) return;
          jaCarregados.add(nome);
          for (const css of o.viteMetadata?.importedCss ?? []) jaCarregados.add(css);
          o.imports.forEach(puxar);
        };
        for (const o of Object.values(bundle)) if (o.type === "chunk" && o.isEntry) puxar(o.fileName);
      },
    },
  };
}
const dependenciasDaPreCarga = (_: string, deps: string[], { hostType }: { hostType: "js" | "html" }) =>
  hostType === "js" ? deps.filter((d) => !jaCarregados.has(d)) : deps;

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
  plugins: [phosphorEnxuto(), react(), preCargaSemRepetir(), swCampo(), mapasPrivados()],
  resolve: { alias: [{ find: /^zxing-reader\.wasm/, replacement: zxingWasm.replaceAll("\\", "/") }] },
  server: { port: 5173, strictPort: true, proxy: { "/v1": api, "/mcp": api } },
  preview: { port: 5173, strictPort: true, proxy: { "/v1": api, "/mcp": api } },
  build: { target: "es2022", sourcemap: "hidden", modulePreload: { resolveDependencies: dependenciasDaPreCarga } },
});
