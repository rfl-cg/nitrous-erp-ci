// Testa o scripts/check-erro-listas.mjs com código sintético. Rode: node --test scripts/check-erro-listas.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { consultasSemTratamento, ganchosDeclarados, ganchosSemTratamento, naoEncontradoSemStatus, pastaDe, PASTAS_FORA_DE_PAGES, RAIZ, semImports, semTratamento, verificar } from "./check-erro-listas.mjs";

const SEM = `const lista = useQuery({ queryKey: ["x"], queryFn });\nreturn lista.data?.items.length ? <T /> : <Empty title="Nenhum boleto" />;`;

test("useQuery sem tratar o erro é achado; com qualquer tratamento passa", () => {
  assert.equal(semTratamento(SEM), true);
  assert.equal(semTratamento(`${SEM}\nif (estadoDaLista(lista, false) === "erro") return <ErroCarregar q={lista} />;`), false);
  assert.equal(semTratamento(`${SEM}\nreturn <CorpoDaLista q={lista} oque="os boletos"><T /></CorpoDaLista>;`), false); // DUP-219
  assert.equal(semTratamento(`${SEM}\nif (lista.isError) toast("x");`), false);
  assert.equal(semTratamento(`${SEM}\nconst m = msg(lista.error);`), false);
  assert.equal(semTratamento(`${SEM}\nif (lista.status === "error") return null;`), false);
});

test("comentário não vale como tratamento; arquivo sem useQuery não conta", () => {
  assert.equal(semTratamento(`${SEM}\n// TODO: usar ErroCarregar e isError`), true);
  assert.equal(semTratamento(`const a = useMutation({ mutationFn });`), false);
  assert.equal(semTratamento(`// useQuery( comentado\nconst a = 1;`), false);
});

// QUAL-17: a parte por arquivo ignora os `import`, aceita ErroOpcoes/opcoesFalharam/erroDoDetalhe e vê useInfiniteQuery e useQuery<T>.
const GANCHO = `import { ErroCarregar } from "../../ui/ErroCarregar";\nexport function useCanais() {\n  return useQuery({ queryKey: ["c"], queryFn });\n}\n`;

test("só o import do ErroCarregar não trata o arquivo: `useQuery(` solto sem tratar é achado", () => {
  assert.equal(semTratamento(`${GANCHO}export function Tela() {\n  useQuery({ queryKey: ["t"], queryFn });\n  return null;\n}\n`), true);
  assert.equal(semTratamento(`import {\n  ErroCarregar,\n  estadoDaLista,\n} from "../../ui/ErroCarregar";\nconst q = useQuery({ queryKey: ["x"], queryFn });\n`), true);
});

test("ErroOpcoes, opcoesFalharam e erroDoDetalhe no código tratam o arquivo", () => {
  assert.equal(semTratamento(`${GANCHO}export function Campo() {\n  const q = useCanais();\n  return <ErroOpcoes q={q} oque="os canais" />;\n}\n`), false);
  assert.equal(semTratamento(`${GANCHO}export const canaisFalharam = opcoesFalharam;\n`), false);
  assert.equal(semTratamento(`const det = useQuery({ queryKey: ["d"], queryFn });\nconst e = erroDoDetalhe(det);\n`), false);
});

test("useInfiniteQuery( e useQuery<Foo>( sem tratar são achados", () => {
  assert.equal(semTratamento(`const l = useInfiniteQuery({ queryKey: ["l"], queryFn });\nreturn l.data;`), true);
  assert.equal(semTratamento(`const l = useQuery<Foo>({ queryKey: ["l"], queryFn });\nreturn l.data;`), true);
  assert.equal(semTratamento(`const l = useQuery<Foo>({ queryKey: ["l"], queryFn });\nif (l.isError) return null;`), false);
});

function repo(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "erro-listas-"));
  for (const [rel, fonte] of Object.entries(arquivos)) {
    const p = join(raiz, "apps/web/src/pages", rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, fonte);
  }
  return raiz;
}

test("sem teto por arquivo (TD-ERRO-LISTAS-e): qualquer tela sem tratamento reprova, em qualquer pasta, e o erro lista cada uma", () => {
  const raiz = repo({ "financeiro/Boletos.tsx": SEM, "fiscal/nfse/Notas.tsx": SEM, "Raiz.tsx": SEM, "vendas/Lista.tsx": `${SEM}\n<ErroCarregar q={lista} />` });
  // As consultas dessas telas também estão caladas; o teto de consultas as cobre para o teste olhar só a regra por arquivo.
  const r = verificar(raiz, { financeiro: { max: 1, motivo: "x" }, fiscal: { max: 1, motivo: "x" }, [RAIZ]: { max: 1, motivo: "x" } });
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /^3 tela\(s\) com useQuery sem tratar o erro/);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/financeiro\/Boletos\.tsx/);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/fiscal\/nfse\/Notas\.tsx/);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/Raiz\.tsx/);
  assert.doesNotMatch(r.erros[0], /vendas\/Lista/);
  assert.equal(r.total, 3);
  assert.equal(r.consultas, 3);
});

test("pasta de pages: a primeira abaixo de pages, ou a raiz", () => {
  assert.equal(pastaDe("financeiro/Boletos.tsx"), "financeiro");
  assert.equal(pastaDe("fiscal/nfse/NotasServico.tsx"), "fiscal");
  assert.equal(pastaDe("Agenda.tsx"), RAIZ);
});

test("consulta calada acima do teto reprova; pasta nova sem teto reprova", () => {
  // Cada arquivo trata o erro em algum lugar (passa na regra por arquivo), mas a consulta `lista` de cima fica calada.
  const calada = `const lista = useQuery({ queryKey: ["x"], queryFn });\nexport function Ok() {\n  const outra = useQuery({ queryKey: ["y"], queryFn });\n  if (outra.isError) return null;\n}\n`;
  const raiz = repo({ "financeiro/Boletos.tsx": calada, "financeiro/Cheques.tsx": calada, "vendas/Lista.tsx": calada, "Raiz.tsx": calada });
  const r = verificar(raiz, { financeiro: { max: 1, motivo: "x" }, [RAIZ]: { max: 1, motivo: "x" } });
  assert.equal(r.erros.length, 2);
  assert.match(r.erros[0], /pages\/financeiro: 2 consulta\(s\).*o teto é 1/);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/financeiro\/Cheques\.tsx:1 lista/);
  assert.match(r.erros[1], /pages\/vendas: 1 consulta\(s\).*o teto é 0/);
  assert.equal(r.total, 0);
  assert.equal(r.consultas, 4);
});

test("toda tela tratando o erro passa, sem aviso; teste (.test.tsx) não conta", () => {
  const raiz = repo({ "financeiro/Boletos.tsx": `${SEM}\nif (lista.isError) return null;`, "estoque/Lotes.test.tsx": SEM });
  const r = verificar(raiz);
  assert.deepEqual(r.erros, []);
  assert.deepEqual(r.avisos, []);
  assert.equal(r.total, 0);
});

test("consultas no teto passam; abaixo do teto e pasta que zerou avisam para baixar", () => {
  const raiz = repo({ "financeiro/Boletos.tsx": `${SEM}\n<ErroCarregar q={lista} />`, "estoque/Lotes.test.tsx": SEM });
  const r = verificar(raiz, { financeiro: { max: 1, motivo: "x" }, vendas: { max: 3, motivo: "x" } });
  assert.deepEqual(r.erros, []);
  assert.equal(r.avisos.length, 2);
  assert.match(r.avisos[0], /pages\/financeiro: nenhuma consulta/);
  assert.match(r.avisos[1], /pages\/vendas: nenhuma consulta/);
  assert.equal(r.total, 0);
});

// QUAL-10: a guarda conta cada consulta, no próprio componente.
const LISTA = (nome, tratamento = "") =>
  `export function ${nome}() {\n  const lista = useQuery({ queryKey: ["${nome}"], queryFn });\n${tratamento}  return <T rows={lista.data} />;\n}\n`;

test("só o import do ErroCarregar não trata a consulta", () => {
  const fonte = `import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";\n${LISTA("Lista")}`;
  assert.deepEqual(consultasSemTratamento(fonte).caladas, [{ nome: "lista", linha: 3 }]);
});

test("import de várias linhas some sem comer o código de baixo", () => {
  const fonte = `import {\n  ErroCarregar,\n  estadoDaLista,\n} from "../../ui/ErroCarregar";\nimport "./x.css";\n${LISTA("Lista")}`;
  assert.equal(semImports(fonte).includes("useQuery"), true);
  assert.equal(semImports(fonte).includes("ErroCarregar"), false);
  assert.deepEqual(consultasSemTratamento(fonte).caladas, [{ nome: "lista", linha: 7 }]);
});

test("duas funções com a mesma `lista`: a que não trata é achada (ComecarDeModelo)", () => {
  const fonte = `${LISTA("Modelos", `  if (estadoDaLista(lista, false) === "erro") return <ErroCarregar q={lista} />;\n`)}\n${LISTA("ComecarDeModelo")}`;
  const { caladas } = consultasSemTratamento(fonte);
  assert.equal(caladas.length, 1);
  assert.equal(caladas[0].nome, "lista");
  assert.match(fonte.split("\n")[caladas[0].linha - 2], /function ComecarDeModelo/);
});

test("componente em `const X = (` é um trecho próprio", () => {
  const fonte = `${LISTA("A", "  if (lista.isError) return null;\n")}export const B = () => {\n  const lista = useQuery({ queryKey: ["b"], queryFn });\n  return null;\n};\n`;
  assert.deepEqual(consultasSemTratamento(fonte).caladas.map((c) => c.linha), [7]);
});

test("cada forma de tratar vale: q={x}, consulta={x}, estadoDaLista, erroDoDetalhe, .isError, .error, .status", () => {
  for (const t of [
    "  <AvisoAtualizar q={lista} />;\n",
    "  <ListaSimples consulta={lista} />;\n",
    "  estadoDaLista(lista, false);\n",
    "  const e = erroDoDetalhe(lista);\n",
    "  if (lista.isError) return null;\n",
    "  const m = msg(lista?.error);\n",
    "  if (lista.status === \"error\") return null;\n",
  ]) assert.deepEqual(consultasSemTratamento(LISTA("A", t)).caladas, [], t);
  // nome parecido não conta
  assert.equal(consultasSemTratamento(LISTA("A", "  if (listas.isError || q={listaB} || consulta={listaC}) return null;\n")).caladas.length, 1);
  // comentário não conta
  assert.equal(consultasSemTratamento(LISTA("A", "  // lista.isError\n")).caladas.length, 1);
});

test("marcador erro-silencioso com motivo cala a consulta; sem motivo reprova", () => {
  const com = LISTA("A").replace("  const lista", "  // erro-silencioso: só esconde a seção opcional\n  const lista");
  assert.deepEqual(consultasSemTratamento(com), { caladas: [], semMotivo: [] });
  const sem = LISTA("A").replace("  const lista", "  // erro-silencioso:\n  const lista");
  assert.deepEqual(consultasSemTratamento(sem), { caladas: [{ nome: "lista", linha: 3 }], semMotivo: [2] });
  const raiz = repo({ "vendas/A.tsx": `${sem}${LISTA("Ok", "  if (lista.isError) return null;\n")}` });
  const r = verificar(raiz, { vendas: { max: 1, motivo: "x" } });
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /vendas\/A\.tsx:2: .*sem motivo/);
});

test("ganchos (`return useQuery(`) ficam fora desta guarda; desestruturação com isError é tratada", () => {
  const fonte = `export function useCanais() {\n  return useQuery({ queryKey: ["c"], queryFn });\n}\nexport function X() {\n  const { data, isError } = useQuery({ queryKey: ["x"], queryFn });\n  return isError ? null : data;\n}\n`;
  assert.deepEqual(consultasSemTratamento(fonte).caladas, []);
});

test("DUP-115: gancho compartilhado que devolve a consulta (`useFuncionarios`) conta como useQuery", () => {
  const cala = `export function A() {\n  const vendedores = useFuncionarios({ enabled: true });\n  return <S options={vendedores.data?.items} />;\n}\n`;
  assert.deepEqual(consultasSemTratamento(cala).caladas, [{ nome: "vendedores", linha: 2 }]);
  assert.equal(semTratamento(cala), true);
  const trata = `export function A() {\n  const funcs = useFuncionarios();\n  return <ErroOpcoes q={funcs} oque="os entregadores" />;\n}\n`;
  assert.deepEqual(consultasSemTratamento(trata).caladas, []);
  // `useFuncionariosOpcoes` (outro gancho, com `select`) segue fora, como os demais ganchos
  assert.deepEqual(consultasSemTratamento(`export function A() {\n  const v = useFuncionariosOpcoes();\n  return v.data;\n}\n`).caladas, []);
});

test("teto por consulta e por pasta: acima reprova com a lista; abaixo avisa", () => {
  const ok = `${LISTA("A", "  if (lista.isError) return null;\n")}`;
  const raiz = repo({ "vendas/A.tsx": `${LISTA("A")}\n${LISTA("B")}${ok}`, "estoque/C.tsx": `${LISTA("C")}${ok}`, "itens/D.tsx": ok });
  const r = verificar(raiz, { vendas: { max: 1, motivo: "x" }, estoque: { max: 2, motivo: "x" } });
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/vendas: 2 consulta\(s\).*o teto é 1/);
  assert.match(r.erros[0], /vendas\/A\.tsx:2 lista\n.*vendas\/A\.tsx:7 lista/);
  assert.ok(r.avisos.some((a) => /estoque: 1 consulta\(s\).*o teto é 2/.test(a)));
  assert.equal(r.consultas, 3);
});

test("desestruturação dentro do componente conta; só `return useQuery(` fica fora", () => {
  const cala = `export function A() {\n  const { data } = useQuery({ queryKey: ["a"], queryFn });\n  return data;\n}\n`;
  assert.deepEqual(consultasSemTratamento(cala).caladas, [{ nome: "{data}", linha: 2 }]);
  for (const campos of ["data, isError", "data, error", "data, status", "data, error: erro"]) {
    const f = `export function A() {\n  const { ${campos} } = useQuery({ queryKey: ["a"], queryFn });\n  return data;\n}\n`;
    assert.deepEqual(consultasSemTratamento(f).caladas, [], campos);
  }
  const marcada = cala.replace("  const {", "  // erro-silencioso: só enfeita o título\n  const {");
  assert.deepEqual(consultasSemTratamento(marcada).caladas, []);
});

test("useInfiniteQuery e argumento de tipo contam; useQueries e useSuspenseQuery ficam fora", () => {
  const f = (chamada) => `export function A() {\n  const lista = ${chamada}({ queryKey: ["a"], queryFn });\n  return lista;\n}\n`;
  assert.equal(consultasSemTratamento(f("useInfiniteQuery")).caladas.length, 1);
  assert.equal(consultasSemTratamento(f("useQuery<Item[]>")).caladas.length, 1);
  assert.equal(consultasSemTratamento(f("useInfiniteQuery <Pagina>")).caladas.length, 1);
  assert.equal(consultasSemTratamento(f("useQueries")).caladas.length, 0);
  assert.equal(consultasSemTratamento(f("useSuspenseQuery")).caladas.length, 0);
});

test("`export default memo(function …` e `export default forwardRef(` começam trecho novo", () => {
  for (const abre of ["export default memo(function B() {", "export default forwardRef(function B(props, ref) {", "export default React.memo(() => {"]) {
    const fonte = `${LISTA("A", "  if (lista.isError) return null;\n")}${abre}\n  const lista = useQuery({ queryKey: ["b"], queryFn });\n  return null;\n});\n`;
    assert.deepEqual(consultasSemTratamento(fonte).caladas, [{ nome: "lista", linha: 7 }], abre);
  }
});

test("marcador sem os dois-pontos reprova e não cala a consulta", () => {
  const f = LISTA("A").replace("  const lista", "  // erro-silencioso só esconde a seção\n  const lista");
  assert.deepEqual(consultasSemTratamento(f), { caladas: [{ nome: "lista", linha: 3 }], semMotivo: [2] });
});

// QUAL-20: chamadas de gancho de consulta.
const LIB = `export function useCanais() {\n  return useQuery({ queryKey: ["c"], queryFn });\n}\nexport const useLojas = () =>\n  useInfiniteQuery<Pagina>({ queryKey: ["l"], queryFn });\nexport function useMedia(q: string) {\n  return useSyncExternalStore(sub, () => matchMedia(q).matches);\n}\nexport function useMe() {\n  return useQuery({ queryKey: ["me"], queryFn });\n}\n`;
const TELA = (corpo) => `import { useCanais, useLojas, useMedia, useMe } from "../../lib/ganchos";\nexport function Tela() {\n${corpo}  return null;\n}\n`;

function repoSrc(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "erro-listas-ganchos-"));
  for (const [rel, fonte] of Object.entries(arquivos)) {
    const p = join(raiz, "apps/web/src", rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, fonte);
  }
  return raiz;
}

test("ganchosDeclarados: `return useQuery(` e `=> useInfiniteQuery<T>(`; gancho que não devolve consulta fica fora", () => {
  assert.deepEqual(ganchosDeclarados(LIB), ["useCanais", "useLojas", "useMe"]);
});

test("gancho declarado num arquivo e chamado noutro sem tratar: achado, com o nome do gancho", () => {
  const raiz = repoSrc({ "lib/ganchos.ts": LIB, "pages/vendas/Tela.tsx": TELA("  const canais = useCanais();\n  const { data: lojas } = useLojas();\n") });
  const r = verificar(raiz, {}, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/vendas: 2 chamada\(s\) de gancho de consulta sem tratar o erro.*o teto é 0/);
  assert.match(r.erros[0], /pages\/vendas\/Tela\.tsx:3 canais = useCanais\(\)/);
  assert.match(r.erros[0], /pages\/vendas\/Tela\.tsx:4 \{data\} = useLojas\(\)/);
  assert.equal(r.chamadasGanchos, 2);
  // no teto passa
  assert.deepEqual(verificar(raiz, {}, { vendas: { max: 2, motivo: "x" } }).erros, []);
});

test("UX-52: sem o ganchos.teto.json (arquivo ausente = teto zero) a chamada de gancho calada reprova; tratada, passa", () => {
  const calada = repoSrc({ "lib/ganchos.ts": LIB, "pages/campo/Tela.tsx": TELA("  const canais = useCanais();\n") });
  const r = verificar(calada); // a raiz temporária não tem scripts/*.teto.json: os tetos vêm de `lerTeto` do arquivo ausente
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/campo: 1 chamada\(s\) de gancho de consulta sem tratar o erro.*o teto é 0/);
  const tratada = repoSrc({ "lib/ganchos.ts": LIB, "pages/campo/Tela.tsx": TELA("  const canais = useCanais();\n  <ErroApoio consultas={[[canais, \"os canais\"]]} />;\n") });
  assert.deepEqual(verificar(tratada).erros, []);
});

test("chamada de gancho tratada com <ErroOpcoes q={x} …/>, estadoDaLista ou o marcador: passa", () => {
  const g = new Set(["useCanais", "useLojas"]);
  for (const corpo of [
    "  const canais = useCanais();\n  <ErroOpcoes q={canais} oque=\"os canais\" />;\n",
    "  const canais = useCanais();\n  if (estadoDaLista(canais, false) === \"erro\") return <ErroCarregar q={canais} />;\n",
    "  // erro-silencioso: só enfeita o título\n  const canais = useCanais();\n",
    "  const { data, isError } = useLojas();\n",
  ]) assert.deepEqual(ganchosSemTratamento(TELA(corpo), g).caladas, [], corpo);
  assert.equal(ganchosSemTratamento(TELA("  // erro-silencioso:\n  const canais = useCanais();\n"), g).caladas.length, 1);
});

test("useMe() fica fora (GANCHOS_FORA); gancho que não devolve useQuery (useMedia) fica fora", () => {
  const raiz = repoSrc({ "lib/ganchos.ts": LIB, "pages/vendas/Tela.tsx": TELA("  const { data: me } = useMe();\n  const sessao = useMe();\n  const largo = useMedia(\"(min-width: 900px)\");\n") });
  const r = verificar(raiz, {}, {});
  assert.deepEqual(r.erros, []);
  assert.equal(r.chamadasGanchos, 0);
  assert.deepEqual(ganchosSemTratamento(TELA("  const sessao = useMe();\n"), new Set(["useMe"])).caladas, []);
});

test("teto de ganchos: abaixo e pasta que zerou avisam; as consultas não entram na conta dos ganchos", () => {
  const raiz = repoSrc({ "lib/ganchos.ts": LIB, "pages/vendas/Tela.tsx": TELA("  const canais = useCanais();\n") });
  const r = verificar(raiz, {}, { vendas: { max: 3, motivo: "x" }, itens: { max: 1, motivo: "x" } });
  assert.deepEqual(r.erros, []);
  assert.ok(r.avisos.some((a) => /pages\/vendas: 1 chamada\(s\) de gancho.*o teto é 3/.test(a)));
  assert.ok(r.avisos.some((a) => /pages\/itens: nenhuma chamada de gancho/.test(a)));
  assert.equal(r.consultas, 0);
});

test("gancho que devolve um valor da consulta (`return useQuery({…}).data?.total`) não é gancho de consulta", () => {
  const f = `export function useTotalDaRota(rota: string) {\n  return useQuery({\n    queryKey: ["total", rota],\n    queryFn: () => f(rota),\n  }).data?.total;\n}\nexport const useNome = () => useQuery({ queryKey: ["n"], queryFn })\n  .data;\nexport const useItem = (id: string) => useQuery({ queryKey: ["i", id], queryFn: () => ler(id) });\n`;
  assert.deepEqual(ganchosDeclarados(f), ["useItem"]);
});

test("UX-45: <ErroApoio consultas={[[x, \"…\"], …]} /> trata cada consulta que entra como primeiro item de um par", () => {
  const g = new Set(["useCanais", "useLojas"]);
  const corpo = "  const canais = useCanais();\n  const lojas = useLojas();\n  return <ErroApoio consultas={[[canais, \"os canais\"], [lojas, \"as lojas\"]]} />;\n";
  assert.deepEqual(ganchosSemTratamento(TELA(corpo), g).caladas, []);
  // a consulta que não está em nenhum par continua calada, e um par sem o ErroApoio não vale
  const soUma = "  const canais = useCanais();\n  const lojas = useLojas();\n  return <ErroApoio consultas={[[canais, \"os canais\"]]} />;\n";
  assert.deepEqual(ganchosSemTratamento(TELA(soUma), g).caladas.map((c) => c.nome), ["lojas"]);
  const semComponente = "  const canais = useCanais();\n  const par = [canais, \"os canais\"];\n";
  assert.equal(ganchosSemTratamento(TELA(semComponente), g).caladas.length, 1);
  // a consulta própria (useQuery) também
  assert.deepEqual(consultasSemTratamento(LISTA("A", "  const aviso = <ErroApoio consultas={[[lista, \"a lista\"]]} />;\n")).caladas, []);
  assert.equal(semTratamento(`${GANCHO}export function Campo() {\n  const q = useCanais();\n  return <ErroApoio consultas={[[q, "os canais"]]} />;\n}\n`), false);
});

test("UX-45: o par só vale dentro de consultas={…} do ErroApoio; um `[x, y]` solto (useMemo, deps) não trata", () => {
  const g = new Set(["useCentros", "useLojas"]);
  const planta = "  const centros = useCentros();\n  const lojas = useLojas();\n  const dobro = useMemo(() => f(lojas), [lojas, tipo]);\n  return <ErroApoio consultas={[[centros, \"os centros\"]]} />;\n";
  assert.deepEqual(ganchosSemTratamento(TELA(planta), g).caladas.map((c) => c.nome), ["lojas"]);
  // vários ErroApoio e consultas em várias linhas: cada um vale
  const varios = "  const centros = useCentros();\n  const lojas = useLojas();\n  return (\n    <>\n      <ErroApoio consultas={[[centros, OQUE.centros]]} />\n      <ErroApoio\n        consultas={[\n          [lojas, OQUE.lojas],\n        ]}\n      />\n    </>\n  );\n";
  assert.deepEqual(ganchosSemTratamento(TELA(varios), g).caladas, []);
});

test("opcoesFalharam(x) trata a consulta e a chamada de gancho, como no arquivo", () => {
  assert.deepEqual(consultasSemTratamento(LISTA("A", "  if (opcoesFalharam(lista)) return null;\n")).caladas, []);
  assert.deepEqual(ganchosSemTratamento(TELA("  const canais = useCanais();\n  const falhou = opcoesFalharam(canais);\n"), new Set(["useCanais"])).caladas, []);
});

test("gancho local de mesmo nome que não é de consulta vale no lugar do de fora", () => {
  const local = `function useCanais(chave: unknown[]) {\n  const servidor = useQuery({ queryKey: chave, queryFn });\n  if (servidor.isError) return { itens: [] };\n  return { itens: servidor.data ?? [] };\n}\nexport function Tela() {\n  const canais = useCanais(["c"]);\n  return null;\n}\n`;
  assert.deepEqual(ganchosSemTratamento(local, new Set(["useCanais"])).caladas, []);
  // sem o gancho local, a chamada do de fora conta
  assert.equal(ganchosSemTratamento(TELA("  const canais = useCanais();\n"), new Set(["useCanais"])).caladas.length, 1);
});

test("arquivo só com ganchos de consulta (`return useQuery(`) passa sem tratamento: quem chama trata (QUAL-20)", () => {
  assert.equal(semTratamento(GANCHO), false);
  assert.equal(semTratamento(LIB), false);
  // a consulta devolvida com `.data` não é de gancho de consulta: conta
  assert.equal(semTratamento(`export function useTotal() {\n  return useQuery({ queryKey: ["t"], queryFn }).data?.total;\n}\n`), true);
  // gancho de consulta junto de uma consulta própria sem tratar: achado
  assert.equal(semTratamento(`${GANCHO}export function Tela() {\n  const t = useQuery({ queryKey: ["t"], queryFn });\n  return t.data;\n}\n`), true);
});

test("reexportação não conta como tratamento", () => {
  const sem = `const t = useQuery({ queryKey: ["t"], queryFn });\n`;
  assert.equal(semTratamento(`${sem}export { opcoesFalharam } from "../../ui/ErroCarregar";\n`), true);
  assert.equal(semTratamento(`${sem}export {\n  ErroCarregar,\n  estadoDaLista,\n} from "../../ui/ErroCarregar";\n`), true);
  assert.equal(semTratamento(`${sem}export * from "../../ui/ErroCarregar";\n`), true);
  assert.equal(semImports(`export { a } from "./a";\nexport const b = 1;\n`).trim(), "export const b = 1;");
});

// QUAL-40: «não encontrado» ao lado de erro ou de `.catch(` só vale depois de separar o 404.
const NAO_ENCONTRADO_ERRADO = {
  condicoes: `if (id && existente.error) return <div className="note warn">Condição não encontrada.</div>;`,
  aprovacao: `{error && <div className="am-erro" role="alert">Pedido não encontrado.</div>}`,
  personalizados: `if (id && (salvo.isError || !salvo.data)) {\n    return <Empty title="Relatório não encontrado" text="Ele não existe." />;\n  }`,
  vale: `.catch(() => (setVale(null), setMsg("Vale não encontrado."), onVale?.(null)));`,
  agenda: `.catch(() => toast("Item não encontrado.", "erro"))`,
};

test("«não encontrado» com erro ou `.catch(` sem separar o 404 reprova (os 5 pontos do QUAL-40)", () => {
  for (const [nome, fonte] of Object.entries(NAO_ENCONTRADO_ERRADO)) {
    const r = naoEncontradoSemStatus(`function Tela() {\n  ${fonte}\n}\n`);
    assert.equal(r.achados.length, 1, nome);
    assert.deepEqual(r.semMotivo, [], nome);
  }
  // o sinal de erro na linha de cima e o texto na de baixo: a linha achada é a do texto
  assert.deepEqual(naoEncontradoSemStatus(NAO_ENCONTRADO_ERRADO.personalizados).achados, [2]);
});

test("«não encontrado» depois de erroDoDetalhe/detalheNaoEncontrado/ehNaoEncontrado/opcoesFalharam (até 3 linhas acima) passa", () => {
  const certo = `if (erroDoDetalhe(p)) return <ErroCarregar q={p} />;\n  if (p.error || !p.data) return <NaoEncontrado titulo="Pessoa não encontrada" />;`;
  assert.deepEqual(naoEncontradoSemStatus(certo).achados, []);
  assert.deepEqual(naoEncontradoSemStatus(`if (detalheNaoEncontrado(q)) return <div>{q.error && "Pedido não encontrado."}</div>;`).achados, []);
  assert.deepEqual(naoEncontradoSemStatus(`.catch((e) => toast(ehNaoEncontrado(e) ? "Item não encontrado." : "Falha", "erro"))`).achados, []);
  assert.deepEqual(naoEncontradoSemStatus(`if (opcoesFalharam(q)) return null;\nconst a = 1;\nconst b = 2;\nif (q.isError) return <Empty title="Lista não encontrada" />;`).achados, []);
  // quatro linhas acima já não vale
  assert.equal(naoEncontradoSemStatus(`if (erroDoDetalhe(p)) return null;\nconst a = 1;\nconst b = 2;\nconst c = 3;\nif (p.error) return <Empty title="Pessoa não encontrada" />;`).achados.length, 1);
});

// QUAL-41: o erro vale no bloco inteiro (e na expressão), não só na linha do texto e na de cima.
const NAO_ENCONTRADO_EM_BLOCO = {
  catchEmVariasLinhas: `api.get(x)\n    .catch((e) => {\n      setCarregando(false);\n      setMsg("Cliente não encontrado");\n    });`,
  ifIsError: `if (q.isError) {\n    limpar();\n    return <Empty title="Venda não encontrada" />;\n  }`,
  catchSemPonto: `try {\n    await salvar();\n  } catch (e) {\n    limpar();\n    toast("Cadastro não encontrado");\n  }`,
  ternario: `const t = q.isError\n    ? "ok"\n    : "Pedido não encontrado";`,
};

test("QUAL-41: «não encontrado» no bloco de um erro (várias linhas) reprova; o 404 separado e a busca vazia passam", () => {
  for (const [nome, fonte] of Object.entries(NAO_ENCONTRADO_EM_BLOCO)) {
    const r = naoEncontradoSemStatus(`function Tela() {\n  ${fonte}\n}\n`);
    assert.equal(r.achados.length, 1, nome);
  }
  // o 5.º: o 404 separado no mesmo bloco passa
  const separado = `api.get(x)\n    .catch((e) => {\n      setCarregando(false);\n      if (ehNaoEncontrado(e)) setMsg("Cliente não encontrado");\n    });`;
  assert.deepEqual(naoEncontradoSemStatus(`function Tela() {\n  ${separado}\n}\n`).achados, []);
  assert.deepEqual(naoEncontradoSemStatus(`function Tela() {\n  if (erroDoDetalhe(q)) {\n    limpar();\n    return <ErroCarregar q={q} />;\n  }\n  return <Empty title="Venda não encontrada" />;\n}\n`).achados, []);
  // e o texto fora de qualquer erro (busca vazia) passa, mesmo com `isError` tratado antes na função
  const vazia = `function Lista() {\n  const q = useQuery({ queryKey: ["c"], queryFn });\n  if (q.isError) return <ErroCarregar q={q} />;\n  const linhas = q.data ?? [];\n  if (linhas.length === 0) {\n    return <Empty title="Cliente não encontrado na busca" />;\n  }\n  return null;\n}\n`;
  assert.deepEqual(naoEncontradoSemStatus(vazia).achados, []);
  // o bloco do erro já fechado não contamina o texto de depois
  assert.deepEqual(naoEncontradoSemStatus(`if (q.isError) {\n  limpar();\n}\nreturn <Empty title="Venda não encontrada" />;`).achados, []);
});

test("QUAL-41: o marcador `// nao-encontrado:ok <motivo>` na linha de cima da abertura do bloco com erro libera o bloco todo", () => {
  const catchMarcado = `try {\n  ler();\n  // nao-encontrado:ok leitura local, sem rede\n} catch (e) {\n  limpar();\n  toast("Carga não encontrada");\n}`;
  assert.deepEqual(naoEncontradoSemStatus(catchMarcado), { achados: [], semMotivo: [] });
  const ifMarcado = `// nao-encontrado:ok o texto vale para qualquer falha\nif (q.isError) {\n  limpar();\n  return <Empty title="Venda não encontrada" />;\n}`;
  assert.deepEqual(naoEncontradoSemStatus(ifMarcado), { achados: [], semMotivo: [] });
  assert.equal(naoEncontradoSemStatus(ifMarcado.replace(/ o texto.*\n/, "\n")).semMotivo.length, 1);
});

test("`// nao-encontrado:ok <motivo>` libera; sem motivo reprova; comentário e texto sem erro por perto não contam", () => {
  const marcado = `// nao-encontrado:ok a mensagem é a da própria falha\nconst m = r.error instanceof Error ? r.error.message : "Documento não encontrado.";`;
  assert.deepEqual(naoEncontradoSemStatus(marcado), { achados: [], semMotivo: [] });
  const semMotivo = naoEncontradoSemStatus(`// nao-encontrado:ok\nconst m = r.error ? "Documento não encontrado." : "";`);
  assert.deepEqual(semMotivo.semMotivo, [1]);
  assert.deepEqual(semMotivo.achados, [2]);
  assert.deepEqual(naoEncontradoSemStatus(`// a nota (rede, 500) dizia «Nota não encontrada» e erro\nconst a = 1;`).achados, []);
  assert.deepEqual(naoEncontradoSemStatus(`if (!carga) return <Empty title="Carga não encontrada" />;`).achados, []);
  assert.deepEqual(naoEncontradoSemStatus(`import { error } from "./não encontrado";\n`).achados, []);
});

test("verificar: o «não encontrado» sem 404 reprova com o arquivo e a linha; com o marcador sem motivo também (teto zero)", () => {
  const raiz = repo({ "Condicoes.tsx": `export function T() {\n  ${NAO_ENCONTRADO_ERRADO.condicoes}\n}\n`, "Ok.tsx": `// nao-encontrado:ok\nconst m = e.error ? "x não encontrado" : "";\n` });
  const r = verificar(raiz, {}, {});
  assert.equal(r.erros.length, 2);
  assert.match(r.erros[0], /2 ponto\(s\) dizem «não encontrado» para qualquer falha/);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/Condicoes\.tsx:2/);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/Ok\.tsx:2/);
  assert.match(r.erros[1], /Ok\.tsx:1: «\/\/ nao-encontrado:ok» sem motivo/);
});

// UX-32: a guarda varre também ui/, shell/, painel/ e assistente-ia/ (fora de pages/), sem teto: caso plantado em cada uma.
function repoFora(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "erro-listas-fora-"));
  mkdirSync(join(raiz, "apps/web/src/pages"), { recursive: true });
  for (const [rel, fonte] of Object.entries(arquivos)) {
    const p = join(raiz, "apps/web/src", rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, fonte);
  }
  return raiz;
}

test("UX-32: as pastas varridas fora de pages são ui, shell, painel e assistente-ia", () => {
  assert.deepEqual(PASTAS_FORA_DE_PAGES, ["ui", "shell", "painel", "assistente-ia"]);
});

test("UX-32: consulta calada em ui, shell, painel e assistente-ia reprova, sem teto, com o caminho e a linha", () => {
  const calada = `export function Caixa() {\n  const q = useQuery({ queryKey: ["x"], queryFn });\n  if (!q.data) return null;\n  return <T />;\n}\n`;
  for (const pasta of PASTAS_FORA_DE_PAGES) {
    const r = verificar(repoFora({ [`${pasta}/Caixa.tsx`]: calada }));
    assert.equal(r.erros.length, 1, pasta);
    assert.match(r.erros[0], /fora de pages\//);
    assert.match(r.erros[0], new RegExp(`apps/web/src/${pasta}/Caixa\\.tsx:2 q`));
    assert.deepEqual(r.foraDePages, [`apps/web/src/${pasta}/Caixa.tsx:2 q`]);
  }
});

test("UX-32: fora de pages, estadoDaLista + ErroCarregar, isError ou o marcador com motivo passam; marcador sem motivo reprova", () => {
  const base = `export function Caixa() {\n  const q = useQuery({ queryKey: ["x"], queryFn });\n`;
  const trata = `${base}  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} compacto />;\n  return <T />;\n}\n`;
  const iserro = `${base}  if (q.isError) return <ErroCarregar q={q} compacto />;\n  return <T />;\n}\n`;
  const marcada = `export function Caixa() {\n  // erro-silencioso: enfeite; sem resposta a tela segue igual\n  const q = useQuery({ queryKey: ["x"], queryFn });\n  return <T />;\n}\n`;
  const semMotivo = marcada.replace("erro-silencioso: enfeite; sem resposta a tela segue igual", "erro-silencioso");
  const r = verificar(repoFora({ "ui/A.tsx": trata, "shell/B.tsx": iserro, "painel/C.tsx": marcada }));
  assert.deepEqual(r.erros, []);
  const ruim = verificar(repoFora({ "ui/D.tsx": semMotivo }));
  assert.ok(ruim.erros.some((e) => /ui\/D\.tsx:2: «\/\/ erro-silencioso» sem/.test(e)));
  assert.ok(ruim.erros.some((e) => /fora de pages\//.test(e)));
});

test("UX-32: chamada de gancho de consulta calada fora de pages reprova; useMe (GANCHOS_FORA) e teste (.test.tsx) ficam fora", () => {
  const gancho = `export function useCanais() {\n  return useQuery({ queryKey: ["c"], queryFn });\n}\n`;
  const usa = `export function Tela() {\n  const c = useCanais();\n  const eu = useMe();\n  return <T />;\n}\n`;
  const r = verificar(repoFora({ "ui/ganchos.ts": gancho, "shell/Tela.tsx": usa, "shell/Tela.test.tsx": usa }));
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /shell\/Tela\.tsx:2 c = useCanais\(\)/);
  assert.doesNotMatch(r.erros[0], /useMe|test\.tsx/);
});
