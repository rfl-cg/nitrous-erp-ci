#!/usr/bin/env node
// Guarda TEST-86 (Go): o que os testes Go não devem escrever à mão. A primeira regra é a espera cega: `time.Sleep(` em `api/**/*_test.go`
// dorme um tempo fixo onde o que se espera é uma condição (lento na máquina boa, frágil na carregada, e 41 s somados antes do TEST-86).
// Esperar trabalho em segundo plano é `dbtest.Esperar(t, cond, limite, msg, intervalo…)` (api/internal/platform/db/dbtest/esperar.go);
// esperar uma sessão presa numa trava é `esperarBloqueados`/`esperarBloqueadosAte` (internal/app); passagem de tempo de dado
// (sincronizado_em, validade) se faz recuando as datas por SQL, como `envelheceClientes`.
// O teto, por arquivo, está em scripts/check-go-testes.teto.json: regra -> arquivo -> { max, motivo }. O teto só desce: arquivo novo ou
// acima do teto reprova; abaixo do teto avisa para baixá-lo. O que testa tempo de verdade (TTL, relógio de parede, atraso de servidor falso,
// prova de que algo NÃO chegou sem estado terminal) leva `// espera:ok motivo` na linha ou na de cima e não conta no teto.
// As regras são o vetor `REGRAS`: cada uma traz `conta(codigo, texto)` (quantas ocorrências na instrução: `codigo` tem o conteúdo dos textos
// entre aspas em branco, `texto` o traz, ambos sem comentários), a `marca` que a libera, a `dica` e, opcional, `exceto` (o caminho,
// relativo à raiz, onde a regra não vale). Outras
// regras de teste Go (o corredor de testes de integração) entram aqui, no mesmo corredor, com o teto delas.
// A análise é a de scripts/check-go-externo.mjs (`instrucoes`): comentários e conteúdo de textos entre aspas não casam; uma chamada
// quebrada em várias linhas conta na linha da abertura.
import { readFileSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { instrucoes } from "./check-go-externo.mjs";
import { achatarTeto, compararComTeto, imprimir, lerTeto, partes } from "./lib/teto.mjs";
import { arquivosDe } from "./lib/varredor.mjs";

const ocorrencias = (re) => (codigo) => [...codigo.matchAll(re)].length;

/** As regras do corredor. `marca` é o comentário que libera a ocorrência (com motivo, na linha da instrução ou na de cima). */
export const REGRAS = [
  {
    id: "sleep",
    // `time.Sleep(` do pacote time (não `x.time.Sleep` nem `espera.Sleep`).
    conta: ocorrencias(/(?<![\w.])time\.Sleep\(/g),
    marca: "espera:ok",
    dica: "espere a condição com dbtest.Esperar (sessão presa em trava: esperarBloqueados; passagem de tempo de dado: recue as datas por SQL); tempo real de propósito leva `// espera:ok motivo`",
  },
  {
    id: "banco-teste",
    // A URL do banco de teste (papel da aplicação ou administrador do compose de dev) escrita à mão: DUP-227. Só o dbtest a conhece.
    conta: (_codigo, texto) => [...texto.matchAll(/nitrous_app:nitrous_app@|nitrous:nitrous@localhost/g)].length,
    marca: "banco-teste:ok",
    exceto: /^api\/internal\/platform\/db\/dbtest\//,
    dica: "use dbtest.Ambiente() (as três URLs, com as variáveis NITROUS_TEST_DATABASE_* e os padrões) ou dbtest.Exigir(t) (pula se o banco não responde); URL de outra coisa que não o banco de teste leva `// banco-teste:ok motivo`",
  },
  {
    id: "sessao-mcp",
    // Abrir a sessão MCP à mão (`mcpSession(t, h, chave)`) em `app/*_test.go`: DUP-229. O preparo de toda ferramenta MCP (criar a chave com os
    // escopos, conferir o 201, abrir a sessão, `t.Fatal`, `Close`) é de `harness.sessaoMCP`/`sessaoMCPNome`/`chaveMCP` (helpers_test.go).
    // A definição (`func mcpSession(`) não conta.
    conta: ocorrencias(/(?<![\w.])(?<!\bfunc\s+)mcpSession\(/g),
    marca: "mcp-sessao:ok",
    exceto: /^(?!api\/internal\/app\/)|\/helpers_test\.go$/,
    dica: "use h.sessaoMCP(t, c, escopos…) (nome «Agente de teste»), h.sessaoMCPNome(t, c, nome, escopos…) ou h.chaveMCP(t, c, nome, escopos…) (chave em texto e id), de helpers_test.go; e o texto da resposta com textoMCP(res); sessão de uma chave que o teste monta de outro jeito (token de outro tipo, duas chaves, falha esperada) leva `// mcp-sessao:ok motivo`",
  },
];

/** Achados num texto Go de teste: [{ regra, linha, trecho, dica }], um por ocorrência não liberada pela marca da regra. */
export function analisar(fonte, regras = REGRAS, caminho = "") {
  const achados = [];
  const marcadas = new Map(regras.map((r) => [r.id, new Set()])); // regra -> linhas com `// <marca> motivo` (o motivo é obrigatório)
  const linhas = fonte.split("\n");
  for (const r of regras) {
    const re = new RegExp(`//\\s*${r.marca.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\s+\\S`);
    linhas.forEach((l, i) => { if (re.test(l)) marcadas.get(r.id).add(i + 1); });
  }
  for (const { linha, texto, codigo } of instrucoes(fonte)) {
    const trecho = texto.replace(/\s+/g, " ").trim().slice(0, 140);
    for (const r of regras) {
      if (r.exceto?.test(caminho)) continue;
      const livres = marcadas.get(r.id);
      if (livres.has(linha) || livres.has(linha - 1)) continue;
      for (let n = r.conta(codigo, texto); n > 0; n--) achados.push({ regra: r.id, linha, trecho, dica: r.dica });
    }
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const caminhoTeto = join(raiz, "scripts", "check-go-testes.teto.json");
  const teto = achatarTeto(lerTeto(caminhoTeto));
  const uso = {}; // "regra\tarquivo" -> mensagens
  for (const arq of arquivosDe(join(raiz, "api"), { extensoes: /_test\.go$/, pastasIgnoradas: ["node_modules", "vendor"] })) {
    const rel = relative(raiz, arq).split(sep).join("/");
    for (const a of analisar(readFileSync(arq, "utf8"), REGRAS, rel)) {
      (uso[`${a.regra}\t${rel}`] ??= []).push(`${rel}:${a.linha} ${a.trecho}  <- ${a.dica}`);
    }
  }
  const nome = (k) => partes(k).join(" em ");
  const resultado = compararComTeto(uso, teto, {
    novo: (k, l) => `${nome(k)}: ${l.length} ocorrência(s) sem teto.\n  ${l.join("\n  ")}`,
    acima: (k, l, max) => `${nome(k)}: ${l.length} ocorrência(s), o teto é ${max}.\n  ${l.join("\n  ")}`,
    abaixo: (k, l, max) => `${nome(k)}: ${l.length}, o teto é ${max}; baixe o teto em scripts/check-go-testes.teto.json.`,
    sumiu: (k) => `${nome(k)}: sem ocorrências; tire do teto em scripts/check-go-testes.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-go-testes: ok (teste Go sem espera de tempo fixo, sem URL de banco nem sessão MCP escritas à mão)");
}
