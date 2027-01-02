import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirFiltros, aplicarFiltros, verLista, verQuadro } from "./helpers/pedido-celular";

// YT-06: quadro (kanban) dos pedidos como segunda visão de Vendas e de Orçamentos. Computador: arrastar o cartão. Celular: abas e
// «Mover para…». Roda também nos perfis de toque (mobile-*.spec.ts).


test("quadro de pedidos: troca de situação, confirmação, coluna travada, visão lembrada e Orçamentos", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const minimo = touch ? 44 : 0;
  const email = emailUnico("quadro", info);
  await cadastrarEmpresa(page, "Quadro E2E", email, { nome: "Admin Quadro" });
  const { get, post } = await apiLogada(page.request, email);

  // ---- preparo: situações (sem automação, com baixa de estoque, travada para o meu grupo, oculta) e pedidos ----
  const grupo = (await get("/auth/me")).grupo_id as string;
  expect(grupo).toBeTruthy();
  const sit = (nome: string, extra: object = {}) => post("/situacoes-pedido/venda", { nome, cor: "azul", ...extra });
  const sA = await sit("Quadro A");
  const sB = await sit("Quadro B", { cor: "verde" });
  const sBaixa = await sit("Quadro Baixa", { cor: "laranja", lanca_estoque: true });
  const sTrava = await sit("Quadro Travada", { cor: "roxo", grupos_bloqueados: [grupo] });
  const sOculta = await sit("Quadro Oculta", { cor: "cinza", exibir_listagem: false });
  const lojas = await get("/lojas");
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do Quadro" });
  const produto = await post("/produtos", { nome: "Produto Quadro", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
  const hoje = hojeBR();
  const venda = (situacao_id: string) => post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id, itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "20,00" }] });
  const v1 = await venda(sA.id);
  const v2 = await venda(sA.id);
  const v3 = await venda(sTrava.id);
  const v4 = await venda(sOculta.id);
  const dados = (id: string) => get(`/vendas/${id}`);

  // ---- a lista segue como padrão; o alternador leva ao quadro ----
  await page.goto("/vendas");
  await expect(page.getByTestId("linha-venda").first()).toBeVisible();
  // no celular o alternador é um item de «Mais ações», sem estado de botão apertado
  if (!perfil(info).celular) await expect(page.getByTestId("visao-lista")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("quadro")).toHaveCount(0);
  await verQuadro(page, info);
  await expect(page.getByTestId("quadro")).toBeVisible();
  const ui = await page.evaluate(() => document.documentElement.dataset.ui);
  const celular = ui === "celular";
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  const cartao = (v: { numero_venda: number }) => page.getByTestId("cartao-pedido").filter({ hasText: `nº ${v.numero_venda}` });
  const irParaAba = async (nome: string) => celular && (await page.getByRole("tab", { name: new RegExp(nome) }).click());
  const moverPelaTela = async (v: { numero_venda: number }, destino: string, nomeDe: string) => {
    if (celular) {
      await irParaAba(nomeDe);
      await cartao(v).getByTestId("mover-para").click();
      await page.getByRole("radio", { name: new RegExp(`^${destino}( |$)`) }).click();
    } else {
      await cartao(v).getByRole("button", { name: /Ações do nº/ }).click();
      await page.getByTestId(`mover-${destino}`).click();
    }
  };
  const arrastar = async (v: { numero_venda: number }, destino: string) => {
    // a trilha rola na lateral: põe a coluna do cartão na ponta esquerda para a vizinha caber na janela
    await cartao(v).evaluate((el) => el.closest<HTMLElement>("[data-col]")!.scrollIntoView({ inline: "start", block: "nearest" }));
    const de = (await cartao(v).boundingBox())!;
    const para = (await page.getByTestId(`coluna-${destino}`).boundingBox())!;
    await page.mouse.move(de.x + de.width / 2, de.y + 30);
    await page.mouse.down();
    await page.mouse.move(de.x + de.width / 2 + 12, de.y + 40, { steps: 3 });
    await page.mouse.move(para.x + para.width / 2, para.y + 160, { steps: 12 });
    await page.mouse.up();
  };

  // colunas = situações da listagem, a oculta só aparece quando escolhida no filtro
  if (!celular) {
    await expect(page.getByTestId("coluna-Quadro A")).toBeVisible();
    await expect(page.getByTestId("coluna-Quadro Travada")).toBeVisible();
    await expect(page.getByTestId("coluna-Quadro Oculta")).toHaveCount(0);
    await expect(page.getByTestId("coluna-Quadro A").getByTestId("cartao-pedido")).toHaveCount(2);
  } else {
    await expect(page.getByRole("tab", { name: /Quadro Oculta/ })).toHaveCount(0);
    await irParaAba("Quadro A");
    await expect(page.getByTestId("cartao-pedido")).toHaveCount(2);
  }

  // ---- sem automação: move na hora, oferece «Desfazer» e a situação muda de verdade ----
  if (celular) await moverPelaTela(v1, "Quadro B", "Quadro A");
  else await arrastar(v1, "Quadro B");
  await expect(page.getByText("Situação: Quadro B")).toBeVisible();
  await expect.poll(async () => (await dados(v1.id)).situacao.nome).toBe("Quadro B");
  await page.getByRole("button", { name: "Desfazer" }).click();
  await expect.poll(async () => (await dados(v1.id)).situacao.nome).toBe("Quadro A");

  // ---- «⋮ › Mover para…» (teclado e toque) faz o mesmo ----
  await moverPelaTela(v1, "Quadro B", "Quadro A");
  await expect.poll(async () => (await dados(v1.id)).situacao.nome).toBe("Quadro B");

  // ---- situação com automação (baixa de estoque): pede confirmação e só então move ----
  await moverPelaTela(v2, "Quadro Baixa", "Quadro A");
  await expect(page.getByRole("dialog", { name: /Mover venda nº \d+ para Quadro Baixa/ })).toBeVisible();
  await expect(page.getByText("Baixa o estoque")).toBeVisible();
  await verificaLayout(page, { minimo });
  expect((await dados(v2.id)).situacao.nome).toBe("Quadro A");
  await page.getByRole("button", { name: "Cancelar" }).click();
  expect((await dados(v2.id)).situacao.nome).toBe("Quadro A");
  await moverPelaTela(v2, "Quadro Baixa", "Quadro A");
  await page.getByTestId("confirmar-mover").click();
  await expect.poll(async () => (await dados(v2.id)).situacao.nome).toBe("Quadro Baixa");
  expect((await dados(v2.id)).estoque_lancado).toBe(true);

  // ---- coluna travada para o meu grupo: cadeado, cartão fixo e sem «Mover para…» ----
  if (celular) {
    await expect(page.getByRole("tab", { name: /Quadro Travada/ })).toBeVisible();
    await irParaAba("Quadro Travada");
    await expect(cartao(v3)).toBeVisible();
    await expect(cartao(v3).getByTestId("mover-para")).toHaveCount(0);
  } else {
    await expect(page.getByTestId("coluna-Quadro Travada").getByTestId("coluna-travada")).toBeVisible();
    await expect(cartao(v3)).toHaveAttribute("title", /Seu grupo não pode/);
    await arrastar(v3, "Quadro A");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    expect((await dados(v3.id)).situacao.nome).toBe("Quadro Travada");
  }

  // ---- situação oculta só aparece quando escolhida no filtro de situação ----
  // no celular a situação se escolhe na folha «Filtrar»
  const situacaoNaFolha = async () => {
    await abrirFiltros(page, info);
    await page.getByRole("group", { name: "Situação" }).getByRole("button", { name: "Quadro Oculta (oculta)", exact: true }).click();
    await aplicarFiltros(page, info);
  };
  if (celular) await situacaoNaFolha();
  else await page.getByLabel("Situação", { exact: true }).selectOption({ label: "Quadro Oculta (oculta)" });
  if (celular) await expect(page.getByRole("tab", { name: /Quadro Oculta/ })).toBeVisible();
  else await expect(page.getByTestId("coluna-Quadro Oculta")).toBeVisible();
  await irParaAba("Quadro Oculta");
  await expect(cartao(v4)).toBeVisible();
  if (celular) await situacaoNaFolha(); // tocar na escolhida tira o filtro
  else await page.getByLabel("Situação", { exact: true }).selectOption({ label: "Todas as situações" });
  await expect(page.getByTestId("quadro")).toBeVisible();

  // ---- a visão fica lembrada na conta: depois de recarregar (e sem o aparelho) continua o quadro ----
  await expect.poll(async () => (await get("/eu/preferencias")).visao_pedidos?.vendas).toBe("quadro");
  await page.evaluate(() => Object.keys(localStorage).filter((k) => k.startsWith("nitrous.preferencias-ui.")).forEach((k) => localStorage.removeItem(k)));
  await page.reload();
  await expect(page.getByTestId("quadro")).toBeVisible();
  if (!celular) await expect(page.getByTestId("visao-quadro")).toHaveAttribute("aria-pressed", "true");

  // ---- Orçamentos tem o próprio alternador e a visão própria (a lista continua padrão) ----
  await page.goto("/orcamentos");
  if (!celular) await expect(page.getByTestId("visao-lista")).toHaveAttribute("aria-pressed", "true");
  await post("/orcamentos", { cliente_id: cliente.id, data: hoje, itens: [{ item_id: produto.id, quantidade: "1" }] });
  await page.reload();
  await expect(page.getByTestId("linha-orcamento").first()).toBeVisible();
  await verQuadro(page, info);
  await expect(page.getByTestId("quadro")).toBeVisible();
  await expect(page.getByTestId("cartao-pedido").first()).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await expect.poll(async () => (await get("/eu/preferencias")).visao_pedidos).toEqual({ vendas: "quadro", orcamentos: "quadro" });

  // ---- voltar à lista deixa tudo como era ----
  await verLista(page, info);
  await expect(page.getByTestId("linha-orcamento").first()).toBeVisible();
  await expect(page.getByTestId("quadro")).toHaveCount(0);
});
