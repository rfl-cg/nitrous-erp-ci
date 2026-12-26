import { hoje } from "./datas";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { escolherOpcaoToque } from "./helpers/campos";
import { perfil } from "./helpers/perfil";
import { ateRevisar, confirmarPagamento, irAoPasso } from "./helpers/pedido-passos";

// data-real-arquivo: a venda do preparo leva a data de hoje do servidor (a troca devolve o que foi vendido hoje); nada aqui confere uma data

// VALE-02: comprovante do vale-compra (A4 e térmica de 80 mm) e «Abrir venda nova com este crédito» na troca.
// Roda no computador e em todos os perfis de toque (a asserção não depende do nome do perfil).


test("troca: comprovante do vale e venda nova aberta em uma ação", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "valetroca", empresa: "Vale Troca E2E", nome: "Dono Vale", base }, info);
  const lojas = await get("/lojas");
  await post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Troca", razao_social: "Comercial Troca Ltda", email: emailUnico("cli-troca", info) });
  const arroz = (await post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] })).id as string;
  const cli = (await get("/clientes?q=Troca")).items[0].id as string;
  const venda = await post("/vendas", { cliente_id: cli, data: hoje(), itens: [{ item_id: arroz, quantidade: "2" }] });
  for (const conta of (await get(`/financeiro/contas-a-receber?origem=venda&origem_id=${venda.id}`)).items) await post(`/financeiro/contas-a-receber/${conta.id}/baixas`, {});

  await entrar(page, email, { titulo: "Dono" });

  // troca de 1 unidade: vale gerado, com o comprovante e a venda nova na mesma tela
  await page.goto("/vendas/devolucoes/nova");
  await page.getByLabel("Tipo de movimentação").selectOption("troca");
  await page.getByTestId("numero-venda").fill("1");
  await page.getByTestId("buscar-venda").click();
  await page.getByLabel("Quantidade a devolver de Arroz 5 kg").fill("1");
  await page.getByTestId("confirmar-devolucao").click();
  await expect(page.getByTestId("devolucao-feita")).toContainText("Troca nº 1 registrada");
  const codigo = (await page.getByTestId("codigo-vale").textContent())!.trim();
  await expect(page.getByTestId("imprimir-vale")).toBeVisible();
  await expect(page.getByTestId("imprimir-vale-cupom")).toBeVisible();
  const vale = await get(`/vales-compra/codigo/${codigo}`);

  // comprovante A4 e cupom de 80 mm: código, valor, cliente, validade e QR; sem rolagem lateral
  for (const formato of ["", "&formato=cupom"]) {
    await page.goto(`/imprimir/vale?id=${vale.id}${formato}`);
    const caixa = page.getByTestId(formato ? "vale-cupom" : "vale-documento");
    await expect(caixa).toBeVisible();
    await expect(caixa).toContainText(codigo);
    await expect(caixa).toContainText(/R\$.13,00/);
    await expect(caixa).toContainText("Comercial Troca Ltda");
    await expect(caixa).toContainText("Sem prazo de validade");
    await expect(caixa.locator("svg")).toBeVisible();
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { tolerancia: 1 });
    }
    // na impressão a página tem o tamanho certo: A4 ou 80 mm de largura
    if (!perfil(info).toque) {
      const pdf = await page.pdf({ preferCSSPageSize: true });
      const m = /\/MediaBox\s*\[\s*0\s+0\s+([\d.]+)\s+([\d.]+)\s*\]/.exec(pdf.toString("latin1"));
      expect(m, "tamanho da página no PDF").toBeTruthy();
      const largura = Number(m![1]);
      if (formato) {
        // O Chromium não reconhece «@page { size: 80mm auto }» (altura «auto» com largura fixa) e gera o PDF em Carta (612 pt); a largura de 80 mm é
        // garantida pela caixa do cupom, que tem de caber nos 80 mm (302 px) da bobina. Registrado em PENDENCIAS.md, «Lote 40».
        const px = (await caixa.boundingBox())!.width;
        expect(px).toBeLessThanOrEqual((80 / 25.4) * 96 + 1);
        expect(px).toBeGreaterThan(200);
      } else expect(largura).toBeCloseTo(595, -1);
    }
  }

  // «Abrir venda nova com este crédito»: cria o rascunho do mesmo cliente com o vale; repetir leva ao mesmo
  await page.goto("/vendas/devolucoes/nova");
  const rascunho = async () => post(`/devolucoes/${(await get("/devolucoes")).items[0].id}/venda-nova`);
  const a = await rascunho();
  expect(a.cliente_id).toBe(cli);
  expect(a.parcelas[0].vale_codigo).toBe(codigo);
  const b = await rascunho();
  expect(b.id).toBe(a.id);
  expect((await get(`/vales-compra/codigo/${codigo}`)).saldo).toBe("13.00"); // o rascunho não gasta o vale
  const lista = await get("/vendas");
  expect(lista.items.filter((v: { id: string }) => v.id === a.id)).toHaveLength(1);

  // pela tela: refaz a troca restante e usa o botão
  await page.goto("/vendas/devolucoes/nova");
  await page.getByLabel("Tipo de movimentação").selectOption("troca");
  await page.getByTestId("numero-venda").fill("1");
  await page.getByTestId("buscar-venda").click();
  await page.getByLabel("Quantidade a devolver de Arroz 5 kg").fill("1");
  await page.getByTestId("confirmar-devolucao").click();
  await expect(page.getByTestId("devolucao-feita")).toContainText("Troca nº 2 registrada");
  await page.getByTestId("abrir-venda-credito").click();
  await expect(page).toHaveURL(/\/vendas\/[0-9a-f-]{36}\/editar$/);
  // pedido em passos (LX-20): ao editar, a tela abre na revisão; volta ao passo do cliente pela trilha
  await irAoPasso(page, 1);
  await expect(page.getByTestId("cliente-escolhido")).toBeVisible();
  // itens no rascunho: 1 unidade (R$ 13,00) cabe no vale; a segunda passa do saldo e divide o pagamento
  await irAoPasso(page, 2); // ao editar não há «Continuar»: a trilha leva aos passos
  await escolherOpcaoToque(page, perfil(info).toque, "Buscar produto por nome, código ou leitor", "Arroz", /Arroz 5 kg/);
  await expect(page.getByTestId("total-pedido")).toHaveText("R$ 13,00");
  await irAoPasso(page, 3);
  await expect(page.getByTestId("aviso-vale-troca")).toContainText("Cobre o total");
  await expect(page.getByLabel("Código do vale-compra")).toHaveValue(/^VC-/);
  if (await page.getByTestId("confirmar-pagamento").isVisible()) await confirmarPagamento(page);
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº");
  await semRolagemLateral(page, { tolerancia: 1 });
});
