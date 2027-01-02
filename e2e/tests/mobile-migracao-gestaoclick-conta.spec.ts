import { expect, test, type Route } from "@playwright/test";
import { MEIO_DIA_FISCAL } from "./datas";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// gestaoclick-63: escolher o que trazer. A pilha de E2E aponta o GestãoClick para uma porta fechada, então as respostas vêm de
// rotas simuladas do navegador (a leitura e a gravação são cobertas pelos testes Go de migracao_gestaoclick_conta_test.go). O
// que se prova aqui é a tela: nada marcado, quanto há de cada recurso, contas por idade com revisão, lista de dados para
// conferir e o que vai no pedido de migrar, em todos os perfis (desktop e toque). Os dados são inventados.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };
const agora = MEIO_DIA_FISCAL;

const recurso = (chave: string, titulo: string, grupo: string) => ({ chave, titulo, grupo, por_loja: false, depende: [], descricao: `Traz ${titulo.toLowerCase()}.` });
const RECURSOS = [
  recurso("clientes", "Clientes", "cadastros"),
  recurso("produtos", "Produtos", "cadastros"),
  recurso("fotos", "Fotos dos produtos", "cadastros"),
  recurso("contas_receber", "Contas a receber em aberto", "contas"),
  recurso("vendas", "Histórico de vendas", "historico"),
];
const TOTAIS: Record<string, number> = { clientes: 259, produtos: 508, fotos: 476, contas_receber: 967, vendas: 1234 };

const SEM_PREVIA = { status: "nenhuma", mensagem: "", progresso: [], recursos: [], problemas: [], lojas_sem_mapa: [], avisos: [], impedimentos: [] };
const PRONTA = { id: "0198a000-0000-7000-8000-00000000000a", status: "pronta", mensagem: "", progresso: [] };

const PREVIA = {
  recursos: [{ recurso: "contas_receber", titulo: "Contas a receber em aberto", total: 967, ja_migrados: 0, amostra: 100, criar: 100, atualizar: 0, ignorar: 0, aguardam: 0, com_erro: 0, erros: [] }],
  avisos: ["Nenhuma mensagem, cobrança ou aviso é disparado pela migração, nem para as contas que entram em aberto."],
  lojas_sem_mapa: [],
  impedimentos: [],
  problemas: [
    { tipo: "sem_ncm", titulo: "Produto sem NCM", loja_gc: "10", externo_id: "400", ref: "Água Mineral Sem Gás 500 ml Garrafa Retornável Caixa com Vinte e Quatro", detalhe: "A nota fiscal vai pedir o NCM" },
    { tipo: "sem_ncm", titulo: "Produto sem NCM", loja_gc: "10", externo_id: "401", ref: "Suco de Uva", detalhe: "A nota fiscal vai pedir o NCM" },
  ],
  contas: {
    desde: "2026-09-27",
    formas_sem_par: ["Fiado da Casa"],
    planos_sem_par: [],
    resumo: [{
      recurso: "contas_receber", loja_gc: "10", loja_nome: "Luxus", entram: 2, valor_entram: "150.00", so_historico: 640, valor_historico: "98765.43",
      faixas: [
        { faixa: "a_vencer", quantidade: 28, valor: "1200.00" },
        { faixa: "ate_30", quantidade: 45, valor: "3400.00" },
        { faixa: "de_31_a_90", quantidade: 75, valor: "5600.00" },
        { faixa: "de_91_a_365", quantidade: 284, valor: "43210.00" },
        { faixa: "mais_de_1_ano", quantidade: 509, valor: "1234567.89" },
      ],
    }],
    revisao: [
      { externo_id: "2", recurso: "contas_receber", loja_gc: "10", ref: "R2 Venda a prazo", pessoa: "Mercadinho Comercial de Alimentos e Bebidas São Sebastião do Sertão Ltda", vencimento: "2026-10-05", valor: "100.00", dias_atraso: 82 },
      { externo_id: "3", recurso: "contas_receber", loja_gc: "10", ref: "R3 Venda a prazo", pessoa: "Ana Ribeiro", vencimento: "2026-12-20", valor: "50.00", dias_atraso: 1 },
    ],
  },
};

test("escolhe o que trazer: nada marcado, quantidades, contas por idade com revisão e lista para conferir", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa GC63", emailUnico("gc63", testInfo), { nome: "Admin GC63" });

  const pedidos: { previa?: Record<string, unknown>; execucao?: Record<string, unknown> } = {};
  let guardada: unknown = SEM_PREVIA;
  const json = (route: Route, corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
  await page.route("**/migracao-gestaoclick/api/**", async (route) => {
    const url = new URL(route.request().url());
    const caminho = url.pathname.slice(url.pathname.indexOf("/migracao-gestaoclick/api") + "/migracao-gestaoclick/api".length);
    const metodo = route.request().method();
    if (caminho === "/conexao") return json(route, { configurada: true, final_access: "AbCd", testado_em: agora, teste_ok: true, teste_mensagem: "Conectado: 1 loja(s) no GestãoClick.", lojas_gc: [{ id: "10", nome: "Luxus" }], mapa_lojas: {}, atualizado_em: agora });
    if (caminho === "/recursos") return json(route, RECURSOS);
    if (caminho === "/contagens") {
      const chaves = (url.searchParams.get("recursos") ?? "").split(",");
      return json(route, { totais: chaves.map((c) => ({ recurso: c, total: TOTAIS[c] ?? 0, parcial: false })) });
    }
    if (caminho === "/previa") {
      if (metodo === "GET") return json(route, guardada);
      pedidos.previa = route.request().postDataJSON();
      guardada = { ...PREVIA, ...PRONTA, escolha: pedidos.previa };
      return json(route, guardada);
    }
    if (caminho === "/execucoes" && metodo === "GET") return json(route, []);
    if (caminho === "/execucoes") {
      pedidos.execucao = route.request().postDataJSON();
      return json(route, { id: "0198a000-0000-7000-8000-000000000001", status: "pendente", recursos: [], mapa_lojas: {}, opcoes: {}, progresso: [], mensagem: "", cancelando: false, qtd_erros: 0, erros: [], criado_por_nome: "Admin GC63", criado_em: agora, atualizado_em: agora, concluido_em: null }, 202);
    }
    return route.fallback();
  });

  await page.goto("/configuracoes/migracao-gestaoclick?aba=api");
  const caixa = (c: string) => page.getByTestId(`gc-recurso-${c}`);
  await expect(caixa("clientes")).toBeVisible({ timeout: 30_000 });
  // nada vem marcado, e cada recurso diz quanto há
  for (const c of Object.keys(TOTAIS)) await expect(caixa(c)).not.toBeChecked();
  await expect(page.getByTestId("gc-qtd-clientes")).toHaveText("259");
  await expect(page.getByTestId("gc-qtd-fotos")).toHaveText("476");
  await expect(page.getByTestId("gc-qtd-vendas")).toHaveText("1.234");
  await expect(page.getByTestId("gc-previa")).toBeDisabled();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);

  await caixa("clientes").check();
  await expect(page.getByTestId("gc-migrar")).toBeEnabled();
  // com contas em aberto, só migra depois de conferir a prévia
  await caixa("contas_receber").check();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await page.getByTestId("gc-previa").click();
  const contas = page.getByTestId("gc-contas");
  await expect(contas.getByRole("heading", { name: "Contas a receber · Luxus" })).toBeVisible();
  await expect(contas.getByText("Há mais de 1 ano")).toBeVisible();
  await expect(contas.getByText("2 contas a lançar em aberto")).toBeVisible();
  await expect(contas.getByText("Fiado da Casa")).toBeVisible();
  await expect(page.getByTestId("gc-migrar")).toBeEnabled();

  // desmarca a que já foi paga
  const revisao = page.getByTestId("gc-revisao-contas_receber");
  await revisao.locator("summary").click();
  const linha = revisao.getByRole("checkbox", { name: /Ana Ribeiro/ });
  await expect(linha).toBeChecked();
  await linha.uncheck();
  await expect(revisao.getByText("1 marcada como já paga")).toBeVisible();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);

  // a lista de dados para conferir baixa em CSV
  const problemas = page.getByTestId("gc-problemas");
  await expect(problemas.getByRole("heading", { name: "2 dados para conferir" })).toBeVisible();
  const download = page.waitForEvent("download");
  await page.getByTestId("gc-problemas-baixar").click();
  expect((await download).suggestedFilename()).toBe("dados-para-conferir-gestaoclick.csv");

  // mudar as escolhas pede outra prévia antes de migrar as contas
  await caixa("produtos").check();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await page.getByTestId("gc-previa").click();
  await expect(page.getByTestId("gc-migrar")).toBeEnabled();

  await page.getByTestId("gc-migrar").click();
  const dialogo = page.getByRole("dialog");
  await expect(dialogo).toContainText("Clientes (259)");
  await expect(dialogo).toContainText("contas serão lançadas em aberto, sem envio de cobranças ou avisos");
  await dialogo.getByRole("button", { name: "Migrar", exact: true }).click();
  await expect.poll(() => pedidos.execucao).toBeTruthy();
  const enviado = pedidos.execucao as { recursos: string[]; opcoes: { contas_desmarcadas?: string[] } };
  expect([...enviado.recursos].sort()).toEqual(["clientes", "contas_receber", "produtos"]);
  expect(enviado.opcoes.contas_desmarcadas).toEqual(["3"]);
  await context.close();
});

test("prévia demorada, escolhas guardadas na aba, mapa de lojas e sobrescrever, com nomes compridos", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa GC63 B", emailUnico("gc63b", testInfo), { nome: "Admin GC63" });

  const longo = "Distribuidora de Bebidas e Alimentos Nordeste Atacadista Ltda ME";
  const semEspaco = "DISTRIBUIDORADEBEBIDASEALIMENTOSNORDESTEATACADISTALTDAMEFILIAL";
  const previa = {
    ...PREVIA,
    recursos: [{ ...PREVIA.recursos[0], com_erro: 1, erros: [{ ref: longo, mensagem: "Cliente ou fornecedor da conta ainda não migrado." }] }],
    lojas_sem_mapa: [{ id: "20", nome: semEspaco }],
    contas: { ...PREVIA.contas, formas_sem_par: [semEspaco], resumo: [{ ...PREVIA.contas.resumo[0], loja_nome: semEspaco }] },
  };
  const feita = { id: "0198a000-0000-7000-8000-000000000002", status: "concluida", recursos: ["clientes"], mapa_lojas: {}, opcoes: {}, progresso: [], mensagem: "Migração concluída.", cancelando: false, qtd_erros: 0, erros: [], criado_por_nome: "Admin GC63", criado_em: agora, atualizado_em: agora, concluido_em: agora };
  let guardada: Record<string, unknown> = SEM_PREVIA;
  let lendo = true;
  let execucao: Record<string, unknown> | undefined;
  const json = (route: Route, corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
  await page.route("**/migracao-gestaoclick/api/**", async (route) => {
    const url = new URL(route.request().url());
    const caminho = url.pathname.slice(url.pathname.indexOf("/migracao-gestaoclick/api") + "/migracao-gestaoclick/api".length);
    const metodo = route.request().method();
    if (caminho === "/conexao") return json(route, { configurada: true, final_access: "AbCd", testado_em: agora, teste_ok: true, teste_mensagem: "Conectado: 2 loja(s) no GestãoClick.", lojas_gc: [{ id: "10", nome: "Luxus" }, { id: "20", nome: semEspaco }], mapa_lojas: {}, atualizado_em: agora });
    if (caminho === "/recursos") return json(route, RECURSOS.map((r) => ({ ...r, precisa_de_loja: r.chave === "produtos" })));
    if (caminho === "/contagens") return json(route, { totais: (url.searchParams.get("recursos") ?? "").split(",").map((c) => ({ recurso: c, total: TOTAIS[c] ?? 0, parcial: false, editados_aqui: url.searchParams.has("so_editados") && c === "produtos" ? 3 : 0 })) });
    if (caminho === "/previa") {
      if (metodo === "POST") {
        guardada = { ...SEM_PREVIA, id: PRONTA.id, status: "lendo", escolha: route.request().postDataJSON(), progresso: [{ recurso: "contas_receber", titulo: "Contas a receber em aberto", status: "executando", total: 967, lidos: 200, criados: 0, atualizados: 0, ignorados: 0, erros: 0 }] };
      } else if (guardada.status === "lendo" && !lendo) {
        guardada = { ...previa, ...PRONTA, escolha: guardada.escolha, lida_em: agora };
      }
      return json(route, guardada);
    }
    if (caminho === "/execucoes" && metodo === "GET") return json(route, [feita]);
    if (caminho === "/execucoes") {
      execucao = route.request().postDataJSON();
      return json(route, { ...feita, status: "pendente", concluido_em: null }, 202);
    }
    if (caminho === "/conferencias") return json(route, { items: [], total: 0, page: 1, per_page: 8 });
    return route.fallback();
  });

  await page.goto("/configuracoes/migracao-gestaoclick?aba=api");
  const caixa = (c: string) => page.getByTestId(`gc-recurso-${c}`);
  await expect(caixa("clientes")).toBeVisible({ timeout: 30_000 });
  // produtos sem loja ligada não roda: o GestãoClick só entregaria a loja padrão
  await caixa("produtos").check();
  await expect(page.getByTestId("gc-falta-loja")).toContainText("Produtos");
  await expect(page.getByTestId("gc-previa")).toBeDisabled();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await page.getByLabel("Loja do Nitrous para Luxus").selectOption({ index: 1 });
  await expect(page.getByTestId("gc-falta-loja")).toHaveCount(0);

  // prévia demorada: a tela mostra o andamento
  await caixa("contas_receber").check();
  await page.getByTestId("gc-previa").click();
  await expect(page.getByTestId("gc-previa-lendo")).toContainText("200 de 967 lidos");
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);
  lendo = false;
  await expect(page.getByTestId("gc-contas")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId("gc-previa-data")).toContainText("A prévia vale por 24 horas");
  // o resumo por tipo se lê inteiro, inclusive «Com erro», sem rolar dentro da caixa (no computador, a 1366 px)
  if (!toque) await page.setViewportSize({ width: 1366, height: 768 });
  const sobra = () => page.getByTestId("gc-previa-resultado").evaluate((previa) => Math.max(0, ...Array.from(previa.querySelectorAll(".table-wrap"), (c) => c.scrollWidth - c.clientWidth)));
  await expect.poll(sobra).toBeLessThanOrEqual(1);
  await semRolagemLateral(page, { repetir: true, tolerancia: 1 });
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);

  // desmarca uma conta, pede para sobrescrever e recarrega: nada se perde
  const revisao = page.getByTestId("gc-revisao-contas_receber");
  await revisao.locator("summary").click();
  await revisao.getByRole("checkbox", { name: /Ana Ribeiro/ }).uncheck();
  await page.getByTestId("gc-sobrescrever").check();
  await page.reload();
  await expect(caixa("produtos")).toBeChecked({ timeout: 30_000 });
  await expect(caixa("contas_receber")).toBeChecked();
  await expect(page.getByTestId("gc-sobrescrever")).toBeChecked();
  await expect(page.getByLabel("Loja do Nitrous para Luxus")).not.toHaveValue("");
  await expect(page.getByTestId("gc-contas")).toBeVisible({ timeout: 15_000 });
  await revisao.locator("summary").click();
  await expect(revisao.getByRole("checkbox", { name: /Ana Ribeiro/ })).not.toBeChecked();
  await semRolagemLateral(page, { repetir: true, tolerancia: 1 });

  // sobrescrever pede confirmação dizendo o que se perde
  await page.getByTestId("gc-migrar").click();
  const dialogo = page.getByRole("dialog");
  await expect(dialogo).toContainText("serão substituídos pela versão do GestãoClick");
  await expect(dialogo).toContainText("Registros alterados ou excluídos no Nitrous até o momento: Produtos (3).");
  await dialogo.getByRole("button", { name: "Migrar", exact: true }).click();
  await expect.poll(() => execucao).toBeTruthy();
  expect((execucao as { opcoes: { sobrescrever_editados?: boolean; contas_desmarcadas?: string[] } }).opcoes).toMatchObject({ sobrescrever_editados: true, contas_desmarcadas: ["3"] });
  await context.close();
});

// GC-71: loja sem conta bancária aparece na prévia, com o atalho para corrigir, e o botão de migrar espera a correção
test("loja sem conta bancária: a prévia diz a loja e onde corrigir, e as contas não são migradas", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa GC71", emailUnico("gc71", testInfo), { nome: "Admin GC71" });

  const loja = "Loja Distribuidora de Bebidas e Alimentos do Recôncavo Baiano";
  const falta = `Loja «${loja}»: nenhuma forma de pagamento ativa para contas a receber. Ative uma em Financeiro › Formas de pagamento.`;
  let guardada: unknown = SEM_PREVIA;
  const json = (route: Route, corpo: unknown) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(corpo) });
  await page.route("**/migracao-gestaoclick/api/**", async (route) => {
    const url = new URL(route.request().url());
    const caminho = url.pathname.slice(url.pathname.indexOf("/migracao-gestaoclick/api") + "/migracao-gestaoclick/api".length);
    if (caminho === "/conexao") return json(route, { configurada: true, final_access: "AbCd", testado_em: agora, teste_ok: true, teste_mensagem: "Conectado: 1 loja(s) no GestãoClick.", lojas_gc: [{ id: "10", nome: "Luxus" }], mapa_lojas: {}, atualizado_em: agora });
    if (caminho === "/recursos") return json(route, RECURSOS);
    if (caminho === "/contagens") return json(route, { totais: (url.searchParams.get("recursos") ?? "").split(",").map((c) => ({ recurso: c, total: TOTAIS[c] ?? 0, parcial: false })) });
    if (caminho === "/execucoes") return json(route, []);
    if (caminho === "/previa") {
      if (route.request().method() === "POST") guardada = { ...PREVIA, ...PRONTA, impedimentos: [{ loja_id: "0198a000-0000-7000-8000-00000000000b", loja, onde: "formas", mensagem: falta }], escolha: route.request().postDataJSON() };
      return json(route, guardada);
    }
    return route.fallback();
  });

  await page.goto("/configuracoes/migracao-gestaoclick?aba=api");
  await page.getByTestId("gc-recurso-contas_receber").check({ timeout: 30_000 });
  await page.getByTestId("gc-previa").click();
  const pendentes = page.getByTestId("gc-impedimentos");
  await expect(pendentes.getByText(falta)).toBeVisible();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await expect(page.getByText("depende dos cadastros pendentes")).toBeVisible();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);
  await semRolagemLateral(page);

  await pendentes.getByRole("link", { name: "Abrir formas de pagamento" }).click();
  await expect(page).toHaveURL(/\/financeiro\/auxiliares\?aba=formas/);
  await expect(page.getByRole("tab", { name: "Formas de pagamento" })).toHaveAttribute("aria-selected", "true");
  await context.close();
});
