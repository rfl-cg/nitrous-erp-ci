#!/usr/bin/env node
// Guarda do TD-ERRO-LISTAS (ROB-20): tela de apps/web/src/pages com `useQuery(` (ou `useInfiniteQuery(`, com ou sem `<T>`) e
// nenhum tratamento de erro (`isError`, `.error`, `status === "error"`, `ErroCarregar`, `ErroOpcoes`, `ErroApoio`, `opcoesFalharam`,
// `CorpoDaLista` (DUP-219: leva o erro por dentro), `estadoDaLista` ou `erroDoDetalhe(`) cai no vazio («Nenhum…») quando a API falha, e a pessoa acha que perdeu os dados. Use `estadoDaLista` +
// `ErroCarregar` (+ `AvisoAtualizar`) de `ui/ErroCarregar.tsx`.
// Desde o TD-ERRO-LISTAS-e não há teto por arquivo: qualquer tela sem tratamento reprova (o teto por pasta, que só descia,
// chegou a zero e saiu).
// QUAL-17: a parte por arquivo pega o que a por consulta não vê: o `useQuery(` solto (sem `const`) e o arquivo sem nenhum
// tratamento. Como a por consulta, ela ignora as linhas de `import` e de reexportação (`export { … } from`): só importar ou
// reexportar `ErroCarregar`/`opcoesFalharam` não trata nada. A consulta que um gancho de consulta devolve inteira
// (`return useQuery(`) não conta aqui: quem chama o gancho trata o erro, e o QUAL-20 confere cada chamada.
// QUAL-10: além do arquivo, conta cada CONSULTA. O arquivo é cortado nas funções de topo (`function`, `export function`,
// `const X = …`, `export default memo(…`); cada `const x = useQuery(` (ou `useInfiniteQuery`, com ou sem `<T>`) precisa
// ser tratada no próprio trecho (`estadoDaLista(x`, `erroDoDetalhe(x`, `q={x}`, `x.isError`, `x.error`, `x.status`) ou ter
// `// erro-silencioso: <motivo>` na linha de cima (sem os dois-pontos ou sem motivo reprova). A desestruturação
// `const { data } = useQuery(` conta também: é tratada só quando pega `isError`, `error` ou `status`.
// Linhas de `import` não contam. Teto por pasta em scripts/check-erro-listas.consultas.teto.json.
// QUAL-20: e cada CHAMADA de gancho de consulta. O script junta os ganchos de apps/web/src que devolvem a consulta
// (`function useX(…) { return useQuery(` e `const useX = (…) => useQuery(`, com ou sem `Infinite`); cada `const x = useX(`
// (ou `const { … } = useX(`) em `pages/` passa pela mesma regra da consulta (`trata`, marcador). Teto por pasta próprio em
// scripts/check-erro-listas.ganchos.teto.json. Ganchos fora da conta ficam em GANCHOS_FORA, cada um com o motivo.
// QUAL-40: «não encontrad[oa]» no alcance de um erro (`isError`, `.error`, `error`, `catch`) diz «a coisa sumiu» para qualquer falha, não só
// para o 404 (rede ou 500 faziam a pessoa achar que perdeu o cadastro). Reprova, sem teto (é zero), a menos que `erroDoDetalhe(`,
// `detalheNaoEncontrado(`, `ehNaoEncontrado(` ou `opcoesFalharam(` apareça no alcance (ou nas 3 linhas de cima de onde ele começa) ou que
// o bloco traga `// nao-encontrado:ok <motivo>` (na linha do texto, na de cima ou na de cima de onde o alcance do erro começa).
// QUAL-41: o alcance é o BLOCO, não duas linhas: a instrução que traz o texto (ternário, `&&`, `.catch(` em várias linhas) mais o cabeçalho de
// cada `{ … }` que o envolve (`if (q.isError) {`, `} catch (e) {`, `.catch((e) => {`), até 12 linhas acima. Usa `fechaChave` de lib/varredor.mjs.
// UX-32: a guarda varre também os componentes de apps/web/src/{ui,shell,painel,assistente-ia} (`PASTAS_FORA_DE_PAGES`): são telas e
// caixas que consultam a API fora de `pages/` e nunca foram conferidas. Sem teto: ali toda consulta (e toda chamada de gancho de
// consulta) trata o erro no próprio componente ou leva `// erro-silencioso: <motivo>` na linha de cima (só entra com motivo no código).
// Fora desta guarda:
// - a declaração do gancho (`return useQuery(`): quem chama o gancho trata (QUAL-20 confere a chamada);
//   exceção (DUP-115): os ganchos de lib/listas-apoio que devolvem a consulta inteira e substituíram um `useQuery` copiado
//   nas telas (`GANCHOS_CONSULTA`, hoje `useFuncionarios`) contam como `useQuery` na conta por consulta (e saem da conta por
//   chamada de gancho), para a troca não esconder consulta calada;
// - `useQueries` (o resultado é uma lista, tratada item a item com `.some(q => q.isError)` etc., que um nome só não pega);
// - `useSuspenseQuery` (o erro sobe para o ErrorBoundary da rota, não há estado de erro para tratar no componente).
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, fechaChave, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const PAGES = `${SRC}/pages`;
/** UX-32: pastas fora de `pages/` que também consultam a API (componentes de ui, casca, Painel e assistente de IA). */
export const PASTAS_FORA_DE_PAGES = ["ui", "shell", "painel", "assistente-ia"];
const TESTE = /\.test\.tsx?$/;
// DUP-115: ganchos compartilhados que devolvem a consulta inteira (o `useQuery` copiado nas telas virou o gancho).
export const GANCHOS_CONSULTA = ["useFuncionarios"];
const USE_QUERY = "use(?:Infinite)?Query";
const CONSULTA = new RegExp(`\\b(?:${USE_QUERY}|${GANCHOS_CONSULTA.join("|")})\\s*(?:<[^>]*>)?\\s*\\(`);
const TRATA_ERRO = /isError|\.error\b|status === ["']error["']|\bErroCarregar\b|\bCorpoDaLista\b|\bErroOpcoes\b|\bErroApoio\b|\bopcoesFalharam\b|\bestadoDaLista\b|\berroDoDetalhe\(/;
export const RAIZ = "(raiz)";

// Declaração de topo (coluna 0): começa o trecho de um componente.
const TOPO = /^(?:export\s+(?:default\s+)?)?(?:async\s+)?(?:function\b|(?:const|let|var)\s+[\w$]+)|^export\s+default\s+[\w$.]+\s*\(/;
// `const x = useQuery(` (grupo 1) ou `const { a, b: c } = useQuery(` (grupo 2); `useInfiniteQuery` e argumento de tipo valem.
const nomeada = (chamada) => new RegExp(`\\bconst\\s+(?:([A-Za-z_$][\\w$]*)|\\{([^{}]*)\\})\\s*=\\s*(${chamada})\\s*(?:<[^>]*>)?\\s*\\(`, "g");
const CONSULTA_NOMEADA = nomeada(`${USE_QUERY}|${GANCHOS_CONSULTA.join("|")}`);
// Gancho de consulta: `function useX(` ou `const useX =` no topo, com `return useQuery(` ou `=> useQuery(` no próprio trecho
// e a consulta devolvida inteira (`return useQuery({…}).data?.total` devolve um valor, não a consulta: fica fora).
const GANCHO_DECL = /^(?:export\s+)?(?:function\s+(use[A-Z][\w$]*)\b|const\s+(use[A-Z][\w$]*)\s*=)/;
const GANCHO_DEVOLVE = new RegExp(`(?:\\breturn|=>)\\s*${USE_QUERY}\\s*(?:<[^>]*>)?\\s*\\(`, "g");
/** Ganchos de consulta fora da conta do QUAL-20 (nome -> motivo). Só entra gancho com motivo. */
export const GANCHOS_FORA = {
  useMe: "sessão: sem ela o casco nem abre, e o erro vai para a tela de entrada",
};
const CAMPOS_ERRO = new Set(["isError", "error", "status"]);
// Grupo 1: os dois-pontos; grupo 2: o motivo. Sem um dos dois, o marcador reprova.
const MARCADOR = /\/\/\s*erro-silencioso\b(:?)(.*)$/;
const IMPORT = /^import\s[^;"'`]*?\bfrom\s*["'][^"'\n]*["'];?|^import\s*["'][^"'\n]*["'];?|^export\s+(?:type\s+)?(?:\*(?:\s+as\s+[\w$]+)?|\{[^}]*\})\s*from\s*["'][^"'\n]*["'];?/gm;
const esc = (s) => s.replace(/[$]/g, "\\$&");

/** Apaga as linhas de `import` e de reexportação `export { … } from` / `export * from` (mantém as quebras de linha, para contar linhas). */
export const semImports = (codigo) => codigo.replace(IMPORT, (m) => m.replace(/[^\n]/g, " "));

/**
 * A consulta `nome` é tratada no trecho?
 * Frouxidões conhecidas (a guarda pega o esquecimento, não prova o tratamento):
 * - `q={x}` vale em qualquer componente, não só no `ErroCarregar`/`AvisoAtualizar`; `consulta={x}` também (a lista comum que recebe a
 *   consulta inteira, como a `ListaSimples` de vendas, mostra o erro; UX-24);
 * - `x.status` vale em qualquer comparação, até `=== "pending"`;
 * - o trecho ainda tem os textos entre aspas (o `tira` só tira comentários), então `"x.error"` num texto também vale.
 */
export function trata(trecho, nome) {
  const n = `(?<![\\w$])${esc(nome)}(?![\\w$])`;
  // UX-45: `<ErroApoio consultas={[[x, "o plano de contas"], …]} />` trata cada consulta que é o primeiro item de um par DENTRO da
  // expressão `consultas={…}` do ErroApoio (`[x, "o plano de contas"]` ou `[x, OQUE.plano]`); um `[x, y]` em outro lugar não vale.
  const par = new RegExp(`\\[\\s*${n}\\s*,`);
  const apoio = consultasDoApoio(trecho).some((expr) => par.test(expr));
  return apoio || new RegExp(`\\b(?:estadoDaLista|erroDoDetalhe|opcoesFalharam)\\(\\s*${n}|\\b(?:q|consulta)=\\{\\s*${n}\\s*\\}|${n}\\??\\.(?:isError|error|status)\\b`).test(trecho);
}

/** As expressões `consultas={…}` de cada `<ErroApoio` do trecho (texto entre as chaves, com as chaves balanceadas). */
function consultasDoApoio(trecho) {
  const achadas = [];
  for (const m of trecho.matchAll(/<ErroApoio\b/g)) {
    const ini = trecho.indexOf("consultas={", m.index);
    if (ini < 0) continue;
    const abre = ini + "consultas=".length;
    let prof = 0;
    let i = abre;
    for (; i < trecho.length; i++) {
      if (trecho[i] === "{") prof++;
      else if (trecho[i] === "}" && --prof === 0) break;
    }
    achadas.push(trecho.slice(abre + 1, i));
  }
  return achadas;
}

/** Trechos das funções de topo: [{ ini, fim }] em linhas (0-based, fim exclusivo). O que vem antes da primeira é um trecho também. */
function trechos(linhas) {
  const inicios = [0];
  linhas.forEach((l, i) => { if (i > 0 && TOPO.test(l)) inicios.push(i); });
  return inicios.map((ini, k) => ({ ini, fim: inicios[k + 1] ?? linhas.length }));
}

/**
 * Consultas `const x = useQuery(` (e `const { … } = useQuery(`) sem tratar o erro no próprio componente e sem `// erro-silencioso: <motivo>` na linha de cima.
 * Devolve { caladas: [{ nome, linha }], semMotivo: [linha] } (linhas 1-based); `semMotivo` lista marcadores sem motivo.
 */
export function consultasSemTratamento(fonte) {
  const { caladas, semMotivo } = chamadasSemTratamento(fonte, CONSULTA_NOMEADA);
  return { caladas: caladas.map(({ nome, linha }) => ({ nome, linha })), semMotivo };
}

/**
 * Chamadas `const x = useX(` dos ganchos de consulta `ganchos` (nomes) sem tratar o erro (QUAL-20); mesma regra da consulta.
 * Devolve { caladas: [{ nome, linha, chamada }], semMotivo } (`chamada` é o gancho; os marcadores sem motivo são os do arquivo).
 */
export function ganchosSemTratamento(fonte, ganchos) {
  // Gancho local de mesmo nome que não é de consulta (ex.: `useCatalogo` de campo/Catalogo.tsx) vale no lugar do de fora.
  const consulta = new Set(ganchosDeclarados(fonte));
  const locais = new Set(declarados(fonte).filter((g) => !consulta.has(g)));
  const nomes = [...ganchos].filter((g) => !(g in GANCHOS_FORA) && !GANCHOS_CONSULTA.includes(g) && !locais.has(g));
  if (!nomes.length) return { caladas: [], semMotivo: [] };
  return chamadasSemTratamento(fonte, nomeada(nomes.map(esc).join("|")));
}

/** Ganchos de consulta declarados em `fonte` (nomes): `function useX(…) { return useQuery(` e `const useX = (…) => useQuery(`. */
export function ganchosDeclarados(fonte) {
  return declarados(fonte, devolveConsulta);
}

/** Ganchos (`useX`) declarados no topo de `fonte` cujo trecho passa em `filtro` (sem filtro, todos). */
function declarados(fonte, filtro = () => true) {
  const linhas = semImports(tira(fonte)).split("\n");
  const nomes = [];
  for (const { ini, fim } of trechos(linhas)) {
    const m = GANCHO_DECL.exec(linhas[ini]);
    if (m && filtro(linhas.slice(ini, fim).join("\n"))) nomes.push(m[1] ?? m[2]);
  }
  return nomes;
}

/** O trecho devolve a consulta inteira: `return useQuery(…)` sem `.x`, `?.x` ou `[x]` depois do parêntese que fecha. */
function devolveConsulta(trecho) {
  return consultasDevolvidas(trecho).length > 0;
}

/** As consultas que o trecho devolve inteiras: [{ ini, fim }] (posições no trecho; `fim` logo depois do `return useQuery`). */
function consultasDevolvidas(trecho) {
  const achadas = [];
  for (const m of trecho.matchAll(GANCHO_DEVOLVE)) {
    let i = m.index + m[0].length;
    for (let prof = 1; i < trecho.length && prof > 0; i++) prof += trecho[i] === "(" ? 1 : trecho[i] === ")" ? -1 : 0;
    if (!/^\s*(?:\?\.|\.|\[)/.test(trecho.slice(i))) achadas.push({ ini: m.index, fim: m.index + m[0].length });
  }
  return achadas;
}

/** Apaga as consultas que os ganchos de consulta de `codigo` devolvem inteiras (mantém o tamanho e as quebras de linha). */
function semConsultasDeGancho(codigo) {
  const linhas = codigo.split("\n");
  return trechos(linhas)
    .map(({ ini, fim }) => {
      let trecho = linhas.slice(ini, fim).join("\n");
      if (!GANCHO_DECL.test(linhas[ini])) return trecho;
      for (const d of consultasDevolvidas(trecho)) trecho = trecho.slice(0, d.ini) + " ".repeat(d.fim - d.ini) + trecho.slice(d.fim);
      return trecho;
    })
    .join("\n");
}

// QUAL-40: o texto de «não encontrado», o que mostra que há erro por perto e o que prova que o 404 foi separado.
// QUAL-41: «por perto» é o BLOCO (e a expressão), não duas linhas: o sinal vale na instrução que traz o texto (ternário, `&&`, `||`,
// `.catch(` em várias linhas) ou no cabeçalho de cada bloco `{ … }` que o envolve (`if (q.isError) {`, `catch (e) {`, `.catch((e) => {`).
const NAO_ENCONTRADO = /não encontrad[oa]/gi;
const SINAL_DE_ERRO = /\bisError\b|\.error\b|\berror\b|\bcatch\b/;
const SEPARA_404 = /\b(?:erroDoDetalhe|detalheNaoEncontrado|ehNaoEncontrado|opcoesFalharam)\(/;
const LINHAS_ACIMA = 3;
const LINHAS_DO_BLOCO = 12;
const MARCADOR_404 = /\/\/\s*nao-encontrado:ok\b(.*)$/;

/** Começo da instrução que contém `pos`: logo depois do último `;`, `{` ou `}` antes dele (e nunca antes de `piso`). */
function inicioDaInstrucao(texto, pos, piso) {
  let i = pos - 1;
  while (i >= piso && ";{}".indexOf(texto[i]) < 0) i--;
  i = i < piso ? piso : i + 1;
  while (i < pos && /\s/.test(texto[i])) i++; // a instrução começa no primeiro caractere, não na quebra de linha de antes
  return i;
}

/**
 * Linhas (1-based) que dizem «não encontrad[oa]» ao lado de erro ou de `.catch(`/`catch (e)` sem separar o 404 (QUAL-40, QUAL-41).
 * O alcance do erro é o bloco: a instrução do texto e o cabeçalho de cada `{ … }` que o envolve, olhando até 12 linhas acima.
 * Devolve { achados: [linha], semMotivo: [linha] }; `semMotivo` lista `// nao-encontrado:ok` sem o motivo.
 */
export function naoEncontradoSemStatus(fonte) {
  const bruto = fonte.split("\n");
  const texto = semImports(tira(fonte));
  const linhas = texto.split("\n");
  const inicios = [];
  linhas.reduce((pos, l) => (inicios.push(pos), pos + l.length + 1), 0);
  const achados = [];
  const semMotivo = [];
  bruto.forEach((l, i) => {
    const m = MARCADOR_404.exec(l);
    if (m && m[1].trim() === "") semMotivo.push(i + 1);
  });
  const linhaDe = (pos) => {
    let l = 0;
    while (l + 1 < inicios.length && inicios[l + 1] <= pos) l++;
    return l;
  };
  for (const { index: pos } of texto.matchAll(NAO_ENCONTRADO)) {
    const i = linhaDe(pos);
    const piso = inicios[Math.max(0, i - LINHAS_DO_BLOCO)];
    const fimDaLinha = inicios[i] + linhas[i].length;
    // alcances: a instrução do texto e o cabeçalho de cada bloco `{` (dentro das 12 linhas) que ainda está aberto no texto
    const alcances = [[inicioDaInstrucao(texto, pos, piso), fimDaLinha]];
    for (let k = piso; k < pos; k++) {
      if (texto[k] === "{" && fechaChave(texto, k) > pos) alcances.push([inicioDaInstrucao(texto, k, piso), k]);
    }
    const comSinal = alcances.filter(([ini, fim]) => SINAL_DE_ERRO.test(texto.slice(ini, fim)));
    if (!comSinal.length) continue;
    const ini = linhaDe(Math.min(...comSinal.map(([a]) => a))); // linha onde o bloco com erro começa
    if (linhas.slice(Math.max(0, ini - LINHAS_ACIMA), i + 1).some((x) => SEPARA_404.test(x))) continue;
    const marca = [bruto[i - 1], bruto[i], bruto[ini - 1], bruto[ini]].some((x) => {
      const m = MARCADOR_404.exec(x ?? "");
      return m && m[1].trim() !== "";
    });
    if (!marca && !achados.includes(i + 1)) achados.push(i + 1);
  }
  return { achados, semMotivo };
}

function chamadasSemTratamento(fonte, chamada) {
  const bruto = fonte.split("\n");
  const linhas = semImports(tira(fonte)).split("\n");
  const caladas = [];
  const semMotivo = [];
  const marcaValida = (m) => m && m[1] === ":" && m[2].trim() !== "";
  bruto.forEach((l, i) => {
    const m = MARCADOR.exec(l);
    if (m && !marcaValida(m)) semMotivo.push(i + 1);
  });
  for (const { ini, fim } of trechos(linhas)) {
    const trecho = linhas.slice(ini, fim).join("\n");
    for (const m of trecho.matchAll(chamada)) {
      let nome = m[1];
      if (nome === undefined) {
        // Desestruturação: tratada quando pega isError, error ou status (com ou sem renomear: `error: e`).
        const campos = m[2].split(",").map((c) => c.split(/[:=]/)[0].trim().replace(/^\.\.\./, "")).filter(Boolean);
        if (campos.some((c) => CAMPOS_ERRO.has(c))) continue;
        nome = `{${campos.join(",")}}`;
      } else if (trata(trecho, nome)) continue;
      const linha = ini + trecho.slice(0, m.index).split("\n").length; // 1-based
      if (marcaValida(MARCADOR.exec(bruto[linha - 2] ?? ""))) continue;
      caladas.push({ nome, linha, chamada: m[3] });
    }
  }
  return { caladas, semMotivo };
}

/** UX-32: apaga a linha logo abaixo de cada `// erro-silencioso: <motivo>` (a consulta que o arquivo cala de propósito não conta como «arquivo sem tratamento»). */
function semLinhasMarcadas(fonte) {
  const linhas = fonte.split("\n");
  return linhas.map((l, i) => {
    const m = i > 0 ? MARCADOR.exec(linhas[i - 1]) : null;
    return m && m[1] === ":" && m[2].trim() !== "" ? "" : l;
  }).join("\n");
}

/**
 * O arquivo consulta a API e não trata o erro em lugar nenhum (comentário, `import` e reexportação não contam). A consulta que um
 * gancho de consulta devolve inteira não conta: quem chama trata (QUAL-20).
 */
export function semTratamento(fonte) {
  const codigo = semImports(tira(fonte));
  return CONSULTA.test(semConsultasDeGancho(codigo)) && !TRATA_ERRO.test(codigo);
}

/** Pasta de `pages` do arquivo: a primeira abaixo de `pages`, ou «(raiz)». */
export function pastaDe(relPages) {
  const p = relPages.split("/");
  return p.length > 1 ? p[0] : RAIZ;
}

/**
 * Confere a pasta `raiz` do repositório; devolve { erros, avisos, total, consultas, caladas }.
 * Tela sem tratamento nenhum reprova direto (sem teto); consultas caladas contam contra o teto por pasta.
 */
export function verificar(
  raiz,
  tetoConsultas = lerTeto(join(raiz, "scripts", "check-erro-listas.consultas.teto.json")),
  tetoGanchos = lerTeto(join(raiz, "scripts", "check-erro-listas.ganchos.teto.json")),
) {
  const base = join(raiz, PAGES);
  const ganchos = new Set();
  for (const arq of arquivosDe(join(raiz, SRC), { excluir: TESTE })) for (const g of ganchosDeclarados(readFileSync(arq, "utf8"))) ganchos.add(g);
  const achados = [];
  const usoConsultas = {};
  const usoGanchos = {};
  const marcadores = [];
  const naoEncontrados = [];
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const fonte = readFileSync(arq, "utf8");
    const rel = relative(base, arq).split("\\").join("/");
    const { caladas, semMotivo } = consultasSemTratamento(fonte);
    for (const c of caladas) (usoConsultas[pastaDe(rel)] ??= []).push(`${PAGES}/${rel}:${c.linha} ${c.nome}`);
    for (const c of ganchosSemTratamento(fonte, ganchos).caladas) (usoGanchos[pastaDe(rel)] ??= []).push(`${PAGES}/${rel}:${c.linha} ${c.nome} = ${c.chamada}()`);
    for (const l of semMotivo) marcadores.push(`${PAGES}/${rel}:${l}: «// erro-silencioso» sem «:» ou sem motivo; escreva «// erro-silencioso: <motivo>» dizendo por que a consulta pode calar o erro.`);
    const nao = naoEncontradoSemStatus(fonte);
    for (const l of nao.achados) naoEncontrados.push(`${PAGES}/${rel}:${l}`);
    for (const l of nao.semMotivo) marcadores.push(`${PAGES}/${rel}:${l}: «// nao-encontrado:ok» sem motivo; escreva «// nao-encontrado:ok <motivo>» dizendo por que o texto vale para qualquer falha.`);
    if (semTratamento(fonte)) achados.push(`${PAGES}/${rel}`);
  }
  const naoEncontrado = naoEncontrados.length
    ? [`${naoEncontrados.length} ponto(s) dizem «não encontrado» para qualquer falha, não só para o 404. Separe o 404 com erroDoDetalhe/detalheNaoEncontrado/ehNaoEncontrado (lib/erro.ts, ui/ErroCarregar.tsx) e mostre o ErroCarregar ou msgErroSimples nas outras falhas, ou marque «// nao-encontrado:ok <motivo>».\n  ${naoEncontrados.join("\n  ")}`]
    : [];
  const telas = achados.length
    ? [`${achados.length} tela(s) com useQuery sem tratar o erro. Use estadoDaLista + ErroCarregar (ui/ErroCarregar.tsx) em vez de cair no «Nenhum…».\n  ${achados.join("\n  ")}`]
    : [];
  const rc = compararComTeto(usoConsultas, tetoConsultas, {
    acima: (pasta, l, max) => `pages/${pasta}: ${l.length} consulta(s) sem tratar o erro no próprio componente, o teto é ${max}. Trate com estadoDaLista/erroDoDetalhe + ErroCarregar, ou marque «// erro-silencioso: <motivo>» na linha de cima.\n  ${l.join("\n  ")}`,
    abaixo: (pasta, l, max) => `pages/${pasta}: ${l.length} consulta(s) sem tratar o erro, o teto é ${max}; baixe o teto em scripts/check-erro-listas.consultas.teto.json.`,
    sumiu: (pasta) => `pages/${pasta}: nenhuma consulta sem tratar o erro; tire do teto em scripts/check-erro-listas.consultas.teto.json.`,
  });
  const rg = compararComTeto(usoGanchos, tetoGanchos, {
    acima: (pasta, l, max) => `pages/${pasta}: ${l.length} chamada(s) de gancho de consulta sem tratar o erro no próprio componente, o teto é ${max}. Trate com <ErroApoio consultas={[[x, "o plano de contas"]]} />, <ErroOpcoes q={x} …/> ou estadoDaLista + ErroCarregar, ou marque «// erro-silencioso: <motivo>» na linha de cima.\n  ${l.join("\n  ")}`,
    abaixo: (pasta, l, max) => `pages/${pasta}: ${l.length} chamada(s) de gancho sem tratar o erro, o teto é ${max}; baixe o teto em scripts/check-erro-listas.ganchos.teto.json.`,
    sumiu: (pasta) => `pages/${pasta}: nenhuma chamada de gancho sem tratar o erro; tire do teto em scripts/check-erro-listas.ganchos.teto.json.`,
  });
  // UX-32: fora de `pages/` não há teto; qualquer consulta, chamada de gancho ou arquivo sem tratamento reprova, com o marcador como saída.
  const fora = [];
  for (const pasta of PASTAS_FORA_DE_PAGES) {
    const dir = join(raiz, SRC, pasta);
    if (!existsSync(dir)) continue;
    for (const arq of arquivosDe(dir, { excluir: TESTE })) {
      const fonte = readFileSync(arq, "utf8");
      const rel = `${SRC}/${pasta}/${relative(dir, arq).split("\\").join("/")}`;
      const { caladas, semMotivo } = consultasSemTratamento(fonte);
      for (const c of caladas) fora.push(`${rel}:${c.linha} ${c.nome}`);
      for (const c of ganchosSemTratamento(fonte, ganchos).caladas) fora.push(`${rel}:${c.linha} ${c.nome} = ${c.chamada}()`);
      for (const l of semMotivo) marcadores.push(`${rel}:${l}: «// erro-silencioso» sem «:» ou sem motivo; escreva «// erro-silencioso: <motivo>» dizendo por que a consulta pode calar o erro.`);
      if (semTratamento(semLinhasMarcadas(fonte)) && !caladas.length) fora.push(rel);
    }
  }
  const foraDePages = fora.length
    ? [`${fora.length} consulta(s) fora de pages/ (${PASTAS_FORA_DE_PAGES.join(", ")}) sem tratar o erro: sem isso a falha da API some ou vira tela errada. Use estadoDaLista + ErroCarregar (ui/ErroCarregar.tsx), ou marque «// erro-silencioso: <motivo>» na linha de cima.\n  ${fora.join("\n  ")}`]
    : [];
  const soma = (u) => Object.values(u).reduce((a, b) => a + b.length, 0);
  return {
    erros: [...telas, ...foraDePages, ...naoEncontrado, ...rc.erros, ...rg.erros, ...marcadores],
    avisos: [...rc.avisos, ...rg.avisos],
    total: achados.length,
    naoEncontrados,
    telas: achados,
    consultas: soma(usoConsultas),
    caladas: usoConsultas,
    chamadasGanchos: soma(usoGanchos),
    ganchosCalados: usoGanchos,
    foraDePages: fora,
  };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  if (process.argv.includes("--listar")) {
    const lista = (titulo, porPasta) => {
      console.log(titulo);
      for (const [p, l] of Object.entries(porPasta)) console.log(`${p} (${l.length}):\n  ${l.join("\n  ")}`);
    };
    console.log(`# arquivos sem tratamento nenhum: ${r.total}`);
    lista(`# consultas caladas: ${r.consultas}`, r.caladas);
    lista(`# chamadas de gancho caladas: ${r.chamadasGanchos}`, r.ganchosCalados);
  }
  console.log(`check-erro-listas: ok (toda tela com useQuery trata o erro; ${r.consultas} consulta(s) e ${r.chamadasGanchos} chamada(s) de gancho calada(s) no teto)`);
}
