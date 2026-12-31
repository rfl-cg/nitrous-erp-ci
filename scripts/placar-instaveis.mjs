// Uso: node scripts/placar-instaveis.mjs [--ultimas 20] [--saida placar.md]
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { parseArgs, stripVTControlCharacters } from "node:util";
import { perfisDoConfig } from "./e2e-fatias.mjs";

const repo = "rfl-cg/nitrous-erp-ci";
const cache = join(homedir(), "nitrous-cache/placar");

export function* doJson(suite) {
  for (const spec of suite.specs ?? []) {
    for (const t of spec.tests) {
      if (["unexpected", "flaky"].includes(t.status))
        yield [spec.file ?? suite.file, spec.line, t.projectName, t.status];
    }
  }
  for (const filha of suite.suites ?? []) yield* doJson(filha);
}

// O reporter list imprime uma linha por tentativa, inclusive em jobs verdes.
export function* doLog(log) {
  for (const linha of stripVTControlCharacters(log).split(/\r?\n/)) {
    const m = linha.match(/([✓✘×])\s+\d+ \[([^\]]+)\] › (.+?\.spec\.ts):(\d+):\d+ › (.+)$/);
    if (!m) continue;
    const [, marca, perfil, arquivo, numero, titulo] = m;
    yield [arquivo, Number(numero), perfil, marca === "✓" ? "expected" : "unexpected",
      titulo.replace(/(?: \(retry #\d+\))? \([\d.]+[a-z]+\)$/, "")];
  }
}

export function consolidar(eventos) {
  const testes = new Map();
  for (const [arquivo, linha, perfil, estado, titulo = ""] of eventos) {
    const local = arquivo.replace(/^(e2e\/)?tests\//, "") + ":" + linha;
    const chave = JSON.stringify([local, perfil, titulo]);
    if (estado === "expected" && !testes.has(chave)) continue;
    testes.set(chave, { local, perfil, instavel: estado !== "unexpected" });
  }
  return [...testes.values()];
}

function baixar(url, nome) {
  const destino = join(cache, nome);
  if (!existsSync(destino)) {
    const dados = execFileSync("gh", ["api", "--allow-escape-sequences", "repos/" + repo + "/actions/" + url],
      { maxBuffer: 128 * 1024 * 1024 });
    const tmp = destino + "." + process.pid;
    writeFileSync(tmp, dados);
    renameSync(tmp, destino);
  }
  return destino;
}

function paginas(url, campo, prefixo) {
  const lista = [];
  for (let i = 1; ; i++) {
    const dados = JSON.parse(readFileSync(baixar(url + (url.includes("?") ? "&" : "?") + "per_page=100&page=" + i, prefixo + "-" + i + ".json")));
    lista.push(...dados[campo]);
    if (lista.length >= dados.total_count || !dados[campo].length) return lista;
  }
}

function* eventos(run, perfis) {
  const base = "runs/" + run.id;
  const chave = run.id + "-" + run.run_attempt;
  const jobs = paginas(base + "/jobs?filter=all", "jobs", chave + "-jobs");
  // Artefatos têm o mesmo nome em tentativas diferentes. Para reruns, use os logs em ordem.
  const arquivos = run.run_attempt === 1 && run.conclusion === "failure"
    ? paginas(base + "/artifacts", "artifacts", chave + "-artefatos") : [];
  for (const job of jobs.sort((a, b) => a.run_attempt - b.run_attempt)) {
    const [perfil, parte] = job.name.split(" ");
    if (!perfis.includes(perfil) || job.conclusion === "skipped") continue;
    const nome = "relatorio-" + perfil + (parte ? "-" + parte.split("/")[0] : "");
    const arquivo = arquivos.find(a => a.name === nome && !a.expired);
    if (arquivo) {
      const zip = baixar("artifacts/" + arquivo.id + "/zip", arquivo.id + ".zip");
      try {
        const json = execFileSync("unzip", ["-p", zip, "*relatorio.json"], { maxBuffer: 128 * 1024 * 1024 });
        yield* doJson(JSON.parse(json));
        continue;
      } catch {
        console.error("Relatório indisponível, lendo log de " + job.id);
      }
    }
    const log = baixar("jobs/" + job.id + "/logs", job.id + ".log");
    yield* doLog(readFileSync(log, "utf8"));
  }
}

function recentes(n) {
  const runs = [];
  for (const fluxo of ["e2e-foco", "e2e-partes"]) {
    const url = "repos/" + repo + "/actions/workflows/" + fluxo + ".yml/runs?status=completed&per_page=" + Math.min(n, 100);
    for (let pagina = 1; ; pagina++) {
      const { workflow_runs } = JSON.parse(execFileSync("gh", ["api", url + "&page=" + pagina], { maxBuffer: 8e6 }));
      runs.push(...workflow_runs);
      if (pagina * 100 >= n || workflow_runs.length < 100) break;
    }
  }
  return runs.sort((a, b) => b.id - a.id).slice(0, n);
}

function placar(runs) {
  const perfis = perfisDoConfig(readFileSync(new URL("../e2e/playwright.config.ts", import.meta.url), "utf8"));
  const linhas = new Map();
  for (const run of runs) {
    const caminho = join(cache, run.id + "-" + run.run_attempt + ".json");
    if (!existsSync(caminho)) writeFileSync(caminho, JSON.stringify(consolidar(eventos(run, perfis))));
    for (const { local, perfil, instavel } of JSON.parse(readFileSync(caminho))) {
      const chave = local + " | " + perfil;
      if (!linhas.has(chave)) linhas.set(chave, { instaveis: 0, falhas: 0, id: run.id });
      linhas.get(chave)[instavel ? "instaveis" : "falhas"]++;
    }
  }
  const tabela = ["# E2E · " + runs.length + " rodadas concluídas", "",
    "| Spec:linha | Perfil | Instáveis | Falhas | Última rodada |", "|---|---|---:|---:|---|"];
  for (const [chave, r] of [...linhas].sort((a, b) => b[1].instaveis - a[1].instaveis || b[1].falhas - a[1].falhas))
    tabela.push(`| ${chave} | ${r.instaveis} | ${r.falhas} | [${r.id}](https://github.com/${repo}/actions/runs/${r.id}) |`);
  return tabela.join("\n") + "\n";
}

if (import.meta.main) {
  const { values } = parseArgs({ options: { ultimas: { type: "string", short: "n", default: "20" }, saida: { type: "string" } } });
  const n = Number(values.ultimas);
  if (!Number.isSafeInteger(n) || n < 1) throw Error("--ultimas exige um inteiro positivo");
  mkdirSync(cache, { recursive: true });
  const md = placar(recentes(n));
  process.stdout.write(md);
  if (values.saida) writeFileSync(values.saida, md);
}
