#!/usr/bin/env node
// Guarda ROB-13 (Go): resposta de serviço de fora é lida com teto (`rede.LerJSON`, `rede.LerCorpo`) e pausa de produção respeita o
// contexto (`espera.Dormir`). Reprova, em api/internal (sem `_test.go`, sem pacotes de apoio a teste: pastas `fake`, `*fake`, `falso*`, `dbtest` e `mailtest`):
//   - `json|xml.NewDecoder(<qualquer>.Body)` e `io.ReadAll(<qualquer>.Body)` sem teto (resposta ou requisição; o corpo de requisição de handler leva http.MaxBytesReader antes e fica no teto);
//   - `io.ReadAll(io.LimitReader(<qualquer>.Body, n))` e `json|xml.NewDecoder(io.LimitReader(<qualquer>.Body, n))` cujo teto não termina
//     em `+1` (ROB-41, ROB-43: sem o byte a mais, resposta maior que o teto chega cortada em silêncio; use rede.LerCorpo ou rede.LerJSON).
//     Não vale para os servidores falsos (`falso*.go`, `fake*.go`), que leem corpo de requisição de teste;
//   - `io.ReadAll(io.LimitReader(<qualquer>, n+1))` fora de `platform/rede` e `platform/httpapi` (DUP-167: o ler-com-teto-e-conferir já é
//     rede.LerCorpo, que devolve rede.ErrCorpoGrande e nunca o corpo cortado). Para o raro caso de verdade diferente, o comentário
//     `// leitura-direta: motivo` na linha da instrução ou na de cima a libera (platform/idempotencia/http.go mede o corpo da requisição);
//   - `time.Sleep(` (só as esperas «só testes» listadas em scripts/check-go-externo.teto.json: arquivo -> { max, motivo });
//   - `http.ErrUseLastResponse` fora de `platform/rede` (DUP-101: cliente que não segue redirecionamento usa rede.SemRedirecionar);
//   - `http.Client{…}` sem `CheckRedirect:` fora de `platform/rede` (SEG-31: o net/http segue até 10 redirecionamentos e, na troca de
//     domínio, só tira Authorization e Cookie; cabeçalho próprio como `apikey` ou `x-api-key` iria junto para o endereço novo). Use
//     `CheckRedirect: rede.SemRedirecionar`. Quando o serviço de verdade responde 3xx no uso normal e a chamada não leva credencial,
//     o comentário `// redirect-ok: motivo` na linha do cliente ou na de cima a libera, mas conta no teto (chave `<arquivo>#redirect-ok`
//     em scripts/check-go-externo.teto.json). Fora desta regra: servidores falsos (`falso*.go`, `fake*.go`) e `_test.go`.
// O teto só desce.
// A análise é por instrução: as quebras de linha dentro de parênteses e colchetes são juntadas (uma chamada quebrada em várias linhas
// é vista inteira); dentro de chaves, cada linha é uma instrução (o corpo de uma closure passada como argumento não vira uma linha só).
// O achado fica na linha onde a instrução começa, e cada ocorrência conta. Comentários saem; o conteúdo de textos entre aspas, runas e
// crases não casa padrão nem conta parênteses. Linha que termina em `.` continua na seguinte (`io.\n\tReadAll(` é `io.ReadAll(`).
import { readFileSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe } from "./lib/varredor.mjs";

// Localiza `io.LimitReader(<x>.Body,` lido por io.ReadAll ou por um decodificador; o teto (segundo argumento) é lido depois,
// por varredura de parênteses balanceados.
const LIMITE_CORPO = /\b(?:io\.ReadAll|(?:json|xml)\.NewDecoder)\(\s*io\.LimitReader\(\s*\w+\.Body\s*,/g;
// Como acima, com qualquer leitor no lugar de `<x>.Body` (o primeiro argumento do io.LimitReader é um identificador, `a.b` ou uma chamada
// como `ctx.BodyReader()`; o teto é lido depois, por parênteses balanceados).
const LIMITE_QUALQUER = /\bio\.ReadAll\(\s*io\.LimitReader\(\s*[\w.]+(?:\(\s*\))?\s*,/g;
// Conversões inteiras que embrulham o teto inteiro: `int64(n+1)` tem o +1 tanto quanto `int64(n)+1`.
const CONVERSAO = /^(?:u?int(?:8|16|32|64)?)\s*(?=\()/;

/** Índice do parêntese que fecha o aberto em `abre` (ou -1). */
function fechamento(codigo, abre) {
  let prof = 0;
  for (let i = abre; i < codigo.length; i++) {
    if (codigo[i] === "(") prof++;
    else if (codigo[i] === ")" && --prof === 0) return i;
  }
  return -1;
}

/** Tira parênteses externos redundantes e conversões inteiras que embrulham a expressão inteira: `(int64(n+1))` -> `n+1`. */
function nucleo(expr) {
  for (;;) {
    expr = expr.trim();
    const conv = CONVERSAO.exec(expr);
    const abre = conv ? conv[0].length : 0;
    if (expr[abre] !== "(" || fechamento(expr, abre) !== expr.length - 1) return expr;
    expr = expr.slice(abre + 1, -1);
  }
}

/** Quantos `io.LimitReader(<x>.Body, teto)` lidos por io.ReadAll ou decodificador têm teto que não termina em `+1`. */
function semMaisUm(codigo) {
  let n = 0;
  for (const m of codigo.matchAll(LIMITE_CORPO)) {
    const inicio = m.index + m[0].length;
    const fim = fechamento(codigo, codigo.lastIndexOf("(", inicio)); // o `(` de io.LimitReader
    if (fim < 0) { n++; continue; } // teto com chave aberta entre linhas (literal, closure): não dá para ler o +1, reprova
    if (!/\+\s*1$/.test(nucleo(codigo.slice(inicio, fim)))) n++;
  }
  return n;
}

/** Quantos `io.ReadAll(io.LimitReader(<x>, n+1))` há (DUP-167), com qualquer leitor: o `+1` é a conta que rede.LerCorpo já faz. */
function lidoComMaisUm(codigo) {
  let n = 0;
  for (const m of codigo.matchAll(LIMITE_QUALQUER)) {
    const inicio = m.index + m[0].length;
    const fim = fechamento(codigo, m.index + m[0].indexOf("io.LimitReader(") + "io.LimitReader".length); // o `(` de io.LimitReader
    if (fim < 0) continue; // sem fechar na instrução: a regra do +1 acima já reprova
    if (/\+\s*1$/.test(nucleo(codigo.slice(inicio, fim).replace(/,\s*$/, "")))) n++; // vírgula final de chamada quebrada
  }
  return n;
}

const ocorrencias = (re) => (codigo) => [...codigo.matchAll(re)].length;

const PADROES = [
  { conta: ocorrencias(/\b(?:json|xml)\.NewDecoder\(\s*\w+\.Body\s*,?\s*\)/g), dica: "use rede.LerJSON(res.Body, limite, &dst) (platform/rede)" },
  { conta: ocorrencias(/\bio\.ReadAll\(\s*\w+\.Body\s*,?\s*\)/g), dica: "use rede.LerCorpo(res.Body, limite) ou rede.LerJSON" },
  {
    conta: semMaisUm,
    dica: "teto sem +1 corta a resposta em silêncio: use rede.LerCorpo(res.Body, limite) ou rede.LerJSON(res.Body, limite, &dst)",
    foraDeFalsos: true,
  },
  {
    conta: lidoComMaisUm,
    dica: "use rede.LerCorpo(leitor, limite): devolve rede.ErrCorpoGrande (nunca o corpo cortado); leitura de verdade diferente leva `// leitura-direta: motivo`",
    foraDeFalsos: true,
    foraDeLeitura: true,
    aceitaMarca: true,
    leituraDireta: true,
  },
  { conta: ocorrencias(/\btime\.Sleep\(/g), dica: "use espera.Dormir(ctx, d) (platform/espera)" },
  { conta: ocorrencias(/\bhttp\.ErrUseLastResponse\b/g), dica: "use CheckRedirect: rede.SemRedirecionar (platform/rede)", foraDeRede: true },
];

/** Instruções de um texto Go: [{ linha, texto, codigo }], com comentários tirados e as quebras de linha dentro de parênteses,
 * colchetes e textos entre crases trocadas por espaço; dentro de chaves, a quebra fecha a instrução. linha é a da abertura da
 * instrução. codigo é o texto com o conteúdo de "…", '…' e `…` trocado por espaços (mesmas posições). Parênteses dentro de
 * textos e runas não contam. */
export function instrucoes(fonte) {
  const out = [];
  let atual = "";
  let codigo = "";
  let inicio = 1;
  let linha = 1;
  const pilha = []; // delimitadores abertos: ( [ {
  let estado = "codigo"; // codigo | bloco | " | ' | `
  const fecha = () => {
    if (atual.trim()) out.push({ linha: inicio, texto: atual, codigo });
    atual = "";
    codigo = "";
    inicio = linha;
  };
  const poe = (c, emTexto = false) => {
    atual += c;
    codigo += emTexto ? " " : c;
  };
  let cola = false; // depois de uma linha que termina em `.`: o seletor continua, sem espaço, na próxima linha com código
  for (let i = 0; i < fonte.length; i++) {
    const c = fonte[i];
    const d = fonte[i + 1];
    if (cola && estado === "codigo" && (c === " " || c === "\t" || c === "\r")) continue;
    if (c === "\n") {
      linha++;
      if (estado === '"' || estado === "'") estado = "codigo"; // texto sem fechar: não deixa o resto do arquivo preso nele
      if (estado === "codigo" && codigo.trimEnd().endsWith(".")) {
        const n = codigo.length - codigo.trimEnd().length; // o mesmo espaço no fim de texto e codigo (fora de texto)
        atual = atual.slice(0, atual.length - n);
        codigo = codigo.slice(0, codigo.length - n);
        cola = true;
        continue;
      }
      const topo = pilha.at(-1);
      if (estado === "`" || ((estado === "codigo" || estado === "bloco") && (topo === "(" || topo === "["))) poe(" ");
      else fecha();
      continue;
    }
    if (estado === "bloco") {
      if (c === "*" && d === "/") { estado = "codigo"; i++; }
      continue;
    }
    if (estado === '"' || estado === "'") {
      if (c === "\\") { poe(c, true); if (i + 1 < fonte.length && fonte[i + 1] !== "\n") poe(fonte[++i], true); }
      else if (c === estado) { estado = "codigo"; poe(c); }
      else poe(c, true);
      continue;
    }
    if (estado === "`") {
      if (c === "`") { estado = "codigo"; poe(c); }
      else poe(c, true);
      continue;
    }
    if (c === "/" && d === "/") {
      while (i + 1 < fonte.length && fonte[i + 1] !== "\n") i++;
      continue;
    }
    if (c === "/" && d === "*") { estado = "bloco"; i++; continue; }
    cola = false;
    if (c === '"' || c === "'" || c === "`") estado = c;
    else if (c === "(" || c === "[" || c === "{") pilha.push(c);
    else if (c === ")" || c === "]" || c === "}") pilha.pop();
    poe(c);
  }
  fecha();
  return out;
}

const DICA_REDIRECT = "use CheckRedirect: rede.SemRedirecionar (platform/rede); só serviço sem credencial que responde 3xx no uso normal leva `// redirect-ok: motivo`";

/** Clientes `http.Client{…}` sem `CheckRedirect:` (SEG-31): [{ linha, trecho, marcado }]. O literal vai da abertura até a chave que fecha,
 * em várias linhas se for o caso (CheckRedirect numa linha de baixo vale). marcado = `// redirect-ok: motivo` na linha da abertura ou na de cima. */
export function clientesSemRedirecionamento(fonte) {
  const instr = instrucoes(fonte);
  let codigo = "";
  const inicios = []; // [deslocamento no codigo, linha da instrução]
  for (const i of instr) {
    inicios.push([codigo.length, i.linha]);
    codigo += i.codigo + "\n";
  }
  const linhaDe = (pos) => { let l = 1; for (const [o, n] of inicios) { if (o > pos) break; l = n; } return l; };
  const marcadas = new Set();
  fonte.split("\n").forEach((l, i) => { if (/\/\/\s*redirect-ok:\s*\S/.test(l)) marcadas.add(i + 1); });
  const out = [];
  for (const m of codigo.matchAll(/\bhttp\.Client\{/g)) {
    const abre = m.index + m[0].length - 1;
    let prof = 0, fim = -1;
    for (let i = abre; i < codigo.length; i++) {
      if (codigo[i] === "{") prof++;
      else if (codigo[i] === "}" && --prof === 0) { fim = i; break; }
    }
    const corpo = codigo.slice(abre, fim < 0 ? codigo.length : fim);
    if (/\bCheckRedirect\s*:/.test(corpo)) continue;
    const linha = linhaDe(m.index);
    out.push({ linha, trecho: codigo.slice(m.index, fim < 0 ? abre + 80 : fim + 1).replace(/\s+/g, " ").trim(), marcado: marcadas.has(linha) || marcadas.has(linha - 1) });
  }
  return out;
}

/** Achados num texto Go: [{ linha, trecho, dica }], um por ocorrência. Ignora comentários e o conteúdo de textos; uma chamada
 * quebrada em várias linhas conta na linha da abertura.
 * falso: o arquivo é um servidor falso de teste (`falso*.go`, `fake*.go`), onde as regras marcadas foraDeFalsos não valem.
 * rede: o arquivo é do pacote platform/rede, onde as regras marcadas foraDeRede não valem.
 * leitura: o arquivo é de platform/rede ou platform/httpapi (donos da leitura com teto), onde as regras marcadas foraDeLeitura não valem.
 * semLeituraDireta: desliga só a regra «leitura com teto» (DUP-167, marcada leituraDireta), para os testes das outras regras
 * não esbarrarem nela sem fingir que o arquivo é de platform/rede ou httpapi. */
export function analisar(fonte, { falso = false, rede = false, leitura = false, semLeituraDireta = false } = {}) {
  const achados = [];
  const marcadas = new Set(); // linhas com `// leitura-direta: motivo` (o motivo é obrigatório)
  fonte.split("\n").forEach((l, i) => { if (/\/\/\s*leitura-direta:\s*\S/.test(l)) marcadas.add(i + 1); });
  for (const { linha, texto, codigo } of instrucoes(fonte)) {
    const trecho = texto.replace(/\s+/g, " ").trim().slice(0, 140);
    for (const p of PADROES) {
      if ((semLeituraDireta && p.leituraDireta) || (falso && p.foraDeFalsos) || ((rede || leitura) && p.foraDeLeitura) || (rede && p.foraDeRede)) continue;
      if (p.aceitaMarca && (marcadas.has(linha) || marcadas.has(linha - 1))) continue;
      for (let n = p.conta(codigo); n > 0; n--) achados.push({ linha, trecho, dica: p.dica });
    }
  }
  if (!rede && !falso) {
    for (const c of clientesSemRedirecionamento(fonte)) if (!c.marcado) achados.push({ linha: c.linha, trecho: c.trecho, dica: DICA_REDIRECT });
  }
  return achados;
}

const relPosix = (rel) => rel.split(sep).join("/");

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-go-externo.teto.json"));
  const uso = {};
  for (const arq of arquivosDe(join(raiz, "api", "internal"), { extensoes: /\.go$/, excluir: /_test\.go$/, pastasIgnoradas: ["node_modules", "fake", "mlfake", "dbtest", "mailtest"] })) {
    const rel = relative(raiz, arq);
    if (/(^|\/)[^/]*(fake|falso)[^/]*\//i.test(rel)) continue; // servidores falsos de teste (nuvemshopfake, mlfake, ...)
    const fonte = readFileSync(arq, "utf8");
    const a = analisar(fonte, {
      falso: /(^|\/)(falso|fake)[^/]*\.go$/i.test(rel),
      rede: rel.split(sep).join("/").startsWith("api/internal/platform/rede/"),
      leitura: /^api\/internal\/platform\/(rede|httpapi)\//.test(rel.split(sep).join("/")),
    });
    if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}  <- ${x.dica}`);
    // Clientes liberados por `// redirect-ok: motivo` contam no teto (o teto só desce): cliente novo sem redirecionamento seguro pede revisão.
    const livres = /(^|\/)(falso|fake)[^/]*\.go$/i.test(rel) || relPosix(rel).startsWith("api/internal/platform/rede/") ? [] : clientesSemRedirecionamento(fonte).filter((c) => c.marcado);
    if (livres.length) uso[`${rel}#redirect-ok`] = livres.map((x) => `${rel}:${x.linha} ${x.trecho}  <- redirect-ok conta no teto`);
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} ocorrência(s) sem teto.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} ocorrência(s), o teto é ${max}.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length}, o teto é ${max}; baixe o teto em scripts/check-go-externo.teto.json.`,
    sumiu: (arq) => `${arq}: sem ocorrências; tire do teto em scripts/check-go-externo.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-go-externo: ok (corpo externo com teto e +1, lido por rede.LerCorpo; pausas com contexto; redirecionamento por rede.SemRedirecionar)");
}
