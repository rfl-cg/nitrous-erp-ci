import { expect, test, type Route } from "@playwright/test";
import { MEIO_DIA_FISCAL } from "./datas";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// TROCA-78: «Desfazer a importação» na aba «Conectar pela API» e a lista, na prévia, dos saldos que não serão importados. As
// respostas do GestãoClick e do desfazimento vêm de rotas simuladas do navegador (a regra é coberta pelos testes Go de
// migracao_desfazer_test.go); a lista de lojas é a real da empresa. O que se prova aqui é a tela, em todos os perfis.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

const agora = MEIO_DIA_FISCAL;
const EXEC = "0198a000-0000-7000-8000-000000000001";
const DESF = "0198a000-0000-7000-8000-0000000000d1";
const PRODUTO = "Conjunto de panelas antiaderentes com tampa de vidro temperado 5 peças edição especial - Vermelho";

const execucao = (o: Record<string, unknown>) => ({
  id: EXEC, status: "concluida", recursos: ["estoque"], mapa_lojas: {}, opcoes: {}, mensagem: "Migração concluída.", cancelando: false, qtd_erros: 0, erros: [], criado_por_nome: "Admin TROCA78", criado_em: agora, atualizado_em: agora,
  concluido_em: agora, progresso: [{ recurso: "estoque", titulo: "Estoque", status: "concluido", total: 3, lidos: 3, criados: 2, atualizados: 0, ignorados: 1, erros: 0 }], ...o,
});

test("desfaz a importação de estoque de uma loja: prévia, confirmação pelo nome da loja e andamento", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa TROCA78", emailUnico("troca78", testInfo), { nome: "Admin TROCA78" });

  let loja = { id: "", nome: "" };
  let desfeito: Record<string, unknown> | null = null;
  let pedido: Record<string, unknown> | null = null;
  const json = (route: Route, corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
  await page.route("**/v1/lojas", async (route) => {
    const resposta = await route.fetch();
    const lojas = (await resposta.json()) as { id: string; nome: string }[];
    loja = lojas[0]!;
    await route.fulfill({ response: resposta });
  });
  await page.route("**/migracao-gestaoclick/api/**", async (route) => {
    const { pathname } = new URL(route.request().url());
    const caminho = pathname.slice(pathname.indexOf("/migracao-gestaoclick/api") + "/migracao-gestaoclick/api".length);
    const metodo = route.request().method();
    if (caminho === "/conexao") {
      await expect.poll(() => loja.id).not.toBe("");
      return json(route, { configurada: true, final_access: "AbCd", testado_em: agora, teste_ok: true, teste_mensagem: "Conectado: 1 loja(s) no GestãoClick.", lojas_gc: [{ id: "10", nome: "Luxus" }], mapa_lojas: { "10": loja.id }, atualizado_em: agora });
    }
    if (caminho === "/recursos") return json(route, [{ chave: "estoque", titulo: "Estoque", grupo: "estoque", por_loja: true, precisa_de_loja: true, depende: [], descricao: "Saldo por loja." }]);
    if (caminho === "/contagens") return json(route, { totais: [{ recurso: "estoque", total: 3, parcial: false }] });
    if (caminho === "/execucoes") return json(route, [execucao({})]);
    if (caminho === "/conferencias") return json(route, { items: [], total: 0, page: 1, per_page: 8 });
    if (caminho === "/previa") {
      return json(route, {
        id: EXEC, status: "pronta", lida_em: agora, escolha: { recursos: ["estoque"], mapa_lojas: { "10": loja.id }, opcoes: {} }, progresso: [], mensagem: "", avisos: [], impedimentos: [], lojas_sem_mapa: [], recursos: [], problemas: [],
        estoque_ignorado: [{ loja_nome: loja.nome, item_id: "0198a000-0000-7000-8000-0000000000a1", ref: PRODUTO, codigo: "PAN-5", quantidade: "1250" }],
      });
    }
    if (caminho === "/desfazer/previa") {
      return json(route, {
        recurso: "estoque", titulo: "Estoque", loja_id: loja.id, loja_nome: loja.nome, total: 3, desfazer: 2, nao_desfazer: 1, quantidade: "13", valor: "0.00",
        motivos: [{ motivo: "Já teve movimento no Nitrous nesta loja: faça a contagem e ajuste o estoque.", quantidade: 1 }],
        bloqueados: [{ id: "0198a000-0000-7000-8000-0000000000a2", ref: PRODUTO, codigo: "PAN-5", quantidade: "1250", motivo: "Já teve movimento no Nitrous nesta loja: faça a contagem e ajuste o estoque." }],
      });
    }
    if (caminho === "/desfazer" && metodo === "POST") {
      pedido = route.request().postDataJSON() as Record<string, unknown>;
      if (pedido.confirmacao !== loja.nome) return route.fulfill({ status: 422, contentType: "application/problem+json", body: JSON.stringify({ title: "Dados inválidos", status: 422, errors: [{ location: "body.confirmacao", message: "Digite o nome da loja exatamente como aparece." }] }) });
      desfeito = {
        ...execucao({ id: DESF, mensagem: "Importação desfeita: 2 registros. 1 registro não foi desfeito: consulte o relatório.", progresso: [{ recurso: "estoque", titulo: "Estoque", status: "concluido", total: 3, lidos: 3, criados: 2, atualizados: 0, ignorados: 1, erros: 0 }] }),
        loja_id: loja.id, loja_nome: loja.nome, motivo: pedido.motivo,
      };
      return json(route, desfeito, 202);
    }
    if (caminho === "/desfazimentos") return json(route, desfeito ? [desfeito] : []);
    return route.fallback();
  });

  await page.goto("/configuracoes/migracao-gestaoclick?aba=api");
  // L4: a prévia mostra antes os saldos que ficarão de fora, com o produto e a quantidade
  const ignorados = page.getByTestId("gc-estoque-ignorado");
  await expect(ignorados.getByRole("heading", { name: "1 saldo de estoque que não será importado" })).toBeVisible({ timeout: 30_000 });
  await expect(ignorados.getByText(PRODUTO)).toBeVisible();
  await expect(ignorados.getByText("Quantidade")).toBeVisible();

  const secao = page.getByTestId("gc-desfazer");
  await expect(secao.getByRole("heading", { name: "Desfazer a importação" })).toBeVisible();
  await page.getByTestId("gc-desfazer-verificar").click();
  const previa = page.getByTestId("gc-desfazer-previa");
  await expect(page.getByTestId("gc-desfazer-sim")).toHaveText("2");
  await expect(page.getByTestId("gc-desfazer-nao")).toHaveText("1");
  await expect(previa.getByRole("heading", { name: "Produtos mantidos, para contagem manual" })).toBeVisible();
  await expect(previa.getByText(PRODUTO)).toBeVisible();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);

  // sem o nome certo da loja, nada começa
  await page.getByTestId("gc-desfazer-abrir").click();
  const janela = page.getByRole("dialog", { name: "Desfazer a importação?" });
  await janela.getByTestId("gc-desfazer-nome").fill("outra loja");
  await janela.getByTestId("gc-desfazer-motivo").fill("Contagem errada na origem");
  await janela.getByTestId("gc-desfazer-confirmar").click();
  await expect(janela.getByTestId("gc-desfazer-erro")).toContainText("Digite o nome da loja");
  await janela.getByTestId("gc-desfazer-nome").fill(loja.nome);
  await janela.getByTestId("gc-desfazer-confirmar").click();
  await expect(janela).toBeHidden();
  expect(pedido).toMatchObject({ recurso: "estoque", loja_id: loja.id, motivo: "Contagem errada na origem" });

  const feito = page.getByTestId("gc-desfazimento").first();
  await expect(feito.getByText("Importação desfeita: 2 registros.")).toBeVisible();
  await expect(feito.getByText("2 desfeitos · 1 mantido")).toBeVisible();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);
  await context.close();
});
