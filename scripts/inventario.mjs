#!/usr/bin/env node
// CD-24: lista os componentes DIRETOS do sistema, com a versão exata em uso, para a tela «Atualizações» do console.
// Roda no build da imagem (deploy/Dockerfile): o contêiner final não tem go.mod nem pnpm-lock.yaml.
// Uso: node scripts/inventario.mjs [raiz do repositório] [arquivo de saída; sem ele, imprime]
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

/** Módulos diretos do go.mod (os «// indirect» ficam de fora). */
export function modulosGo(goMod) {
  const out = [];
  let bloco = false;
  for (const bruta of goMod.split("\n")) {
    const linha = bruta.trim();
    if (linha === "require (") bloco = true;
    else if (linha === ")") bloco = false;
    else if ((bloco || linha.startsWith("require ")) && !linha.includes("// indirect")) {
      const [nome, versao] = linha.replace(/^require /, "").split(/\s+/);
      if (nome?.includes("/") && versao?.startsWith("v")) out.push({ ecossistema: "go", nome, versao });
    }
  }
  return out;
}

const semAspas = (s) => s.replace(/^['"]|['"]$/g, "");

/** Dependências diretas dos pacotes pedidos, lidas da seção «importers» do pnpm-lock.yaml (versão instalada, não a faixa). */
export function pacotesNPM(lock, importadores) {
  const out = [];
  let dentro = false;
  let pacote = "";
  let grupo = "";
  let nome = "";
  for (const linha of lock.split("\n")) {
    if (/^\S/.test(linha)) {
      dentro = linha.trimEnd() === "importers:";
      continue;
    }
    if (!dentro || !linha.trim()) continue;
    const recuo = linha.length - linha.trimStart().length;
    const texto = linha.trim();
    if (recuo === 2) pacote = semAspas(texto.replace(/:( \{\})?$/, ""));
    else if (recuo === 4) grupo = texto.replace(/:$/, "");
    else if (recuo === 6) nome = semAspas(texto.replace(/:$/, ""));
    else if (recuo === 8 && texto.startsWith("version:") && importadores.includes(pacote) && ["dependencies", "devDependencies"].includes(grupo)) {
      const bruta = semAspas(texto.slice("version:".length).trim());
      // pacote do próprio repositório (link:, file:, workspace:) não tem versão publicada
      if (/^(link|file|workspace):/.test(bruta)) continue;
      // «1.2.3(react@19)» é a versão 1.2.3; «npm:outro@1.2.3» é um apelido para outro pacote
      const limpa = bruta.replace(/\(.*$/, "");
      const apelido = /^(?:npm:)?(@?[^@]+)@(\d.*)$/.exec(limpa);
      const item = apelido ? { nome: apelido[1], versao: apelido[2] } : { nome, versao: limpa };
      if (/^\d+\.\d+\.\d+/.test(item.versao)) out.push({ ecossistema: "npm", ...item });
    }
  }
  return out;
}

export function inventario(raiz) {
  const pacotes = readdirSync(join(raiz, "packages"), { withFileTypes: true }).filter((d) => d.isDirectory()).map((d) => `packages/${d.name}`);
  const todos = [
    ...modulosGo(readFileSync(join(raiz, "api/go.mod"), "utf8")),
    ...pacotesNPM(readFileSync(join(raiz, "pnpm-lock.yaml"), "utf8"), ["apps/web", "apps/console", ...pacotes]),
  ];
  const unicos = new Map(todos.map((c) => [`${c.ecossistema} ${c.nome} ${c.versao}`, c]));
  return { componentes: [...unicos.keys()].sort().map((k) => unicos.get(k)) };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [raiz = ".", saida] = process.argv.slice(2);
  const dados = inventario(raiz);
  if (!dados.componentes.some((c) => c.ecossistema === "go") || !dados.componentes.some((c) => c.ecossistema === "npm")) {
    console.error("inventário incompleto: confira api/go.mod e pnpm-lock.yaml");
    process.exit(1);
  }
  const texto = JSON.stringify(dados);
  if (saida) writeFileSync(saida, texto);
  else console.log(texto);
}
