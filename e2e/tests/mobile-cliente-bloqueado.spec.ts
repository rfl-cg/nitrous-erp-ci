import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { emailUnico, entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";

// CAD-04: cliente em espera ou bloqueado para vender (motivo e data de liberação), faixa no orçamento e liberação pelo gerente.
// Roda no computador e nos perfis de toque (celular, tablet).

test("cliente bloqueado: ficha, orçamento livre, venda só com o código do gerente", async ({ page, request }, info) => {
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "bloq", empresa: "Bloqueado E2E", nome: "Dono Bloqueio", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const g = await request.post(base + "/v1/funcionarios", { headers: h, data: { nome: "Gerente E2E", email: emailUnico("gerente", info), lojas: [lojas[0].id], codigo_gerente: "8642", acesso: { permitir: false } } });
  expect(g.ok(), await g.text()).toBeTruthy();
  const p = await request.post(base + "/v1/produtos", { headers: h, data: { nome: "Arroz do bloqueio", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] } });
  expect(p.ok(), await p.text()).toBeTruthy();
  const item = (await p.json()).id as string;
  const c = await request.post(base + "/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome: "Cliente Bloqueado", email: "cliente.bloqueado@nitrous.test", venda_situacao: "bloqueado", venda_motivo: "Cheque devolvido" } });
  expect(c.ok(), await c.text()).toBeTruthy();
  const cliente = (await c.json()).id as string;
  // orçamento continua livre para o cliente bloqueado
  const o = await request.post(base + "/v1/orcamentos", { headers: h, data: { cliente_id: cliente, data: hoje(), itens: [{ item_id: item, quantidade: "1" }] } });
  expect(o.ok(), await o.text()).toBeTruthy();
  const orc = await o.json();
  expect(JSON.stringify(orc.avisos_cadastro)).toContain("bloqueado para vender: Cheque devolvido");

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // a ficha mostra o selo e o motivo, sem rolagem lateral
  await page.goto(`/cadastros/clientes/${cliente}`);
  await expect(page.getByTestId("ficha-venda-situacao")).toContainText("Bloqueado");
  await expect(page.getByTestId("ficha-venda-motivo")).toContainText("Cheque devolvido");
  await semRolagemLateral(page, { referencia: "janela" });

  // o orçamento mostra a faixa de aviso; gerar a venda pede o código do gerente
  await page.goto(`/orcamentos/${orc.id}`);
  await expect(page.getByTestId("avisos-cadastro")).toContainText("Cheque devolvido");
  await page.getByTestId("acoes-pedido").click();
  await page.getByTestId("gerar-venda").click();
  await expect(page.getByTestId("texto-codigo-gerente")).toContainText("bloqueado para vender");
  // no toque o campo do código tem 16 px (sem zoom do teclado)
  if (info.project.use.hasTouch) {
    expect(await page.getByTestId("codigo-gerente").evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
  }
  await page.getByTestId("codigo-gerente").fill("0000");
  await page.getByTestId("confirmar-codigo-gerente").click();
  await expect(page.getByText("Código de gerente inválido.")).toBeVisible(); // código errado: continua pedindo
  await page.getByTestId("codigo-gerente").fill("8642");
  await page.getByTestId("confirmar-codigo-gerente").click();
  await expect(page).toHaveURL(/\/vendas\//);

  // a liberação foi só desta venda: o cliente segue bloqueado e o histórico guarda quem liberou
  expect((await get(`/clientes/${cliente}`)).venda_situacao).toBe("bloqueado");
  const eventos = (await get(`/clientes/${cliente}/eventos`)) as { acao: string }[];
  expect(eventos.some((e) => e.acao === "venda_liberada_gerente")).toBe(true);

  // liberar pela ficha tira o bloqueio de vez
  await page.goto(`/cadastros/clientes/${cliente}`);
  await page.getByTestId("liberar-venda").click();
  await page.getByTestId("codigo-gerente").fill("0000");
  await page.getByTestId("confirmar-codigo-gerente").click();
  await expect(page.getByText("Código de gerente inválido.")).toBeVisible();
  await page.getByTestId("codigo-gerente").fill("8642");
  await page.getByTestId("confirmar-codigo-gerente").click();
  await expect.poll(async () => (await get(`/clientes/${cliente}`)).venda_situacao).toBe("liberado");
});

test("cliente em espera: só avisa, o orçamento vira venda sem código", async ({ page, request }, info) => {
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "espera", empresa: "Espera E2E", nome: "Dono Espera", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await request.post(base + "/v1/produtos", { headers: h, data: { nome: "Arroz da espera", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] } });
  expect(p.ok(), await p.text()).toBeTruthy();
  const item = (await p.json()).id as string;
  const c = await request.post(base + "/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome: "Cliente em Espera", email: "cliente.espera@nitrous.test", venda_situacao: "em_espera", venda_motivo: "Conferir pagamento" } });
  expect(c.ok(), await c.text()).toBeTruthy();
  const cliente = (await c.json()).id as string;
  const o = await request.post(base + "/v1/orcamentos", { headers: h, data: { cliente_id: cliente, data: hoje(), itens: [{ item_id: item, quantidade: "1" }] } });
  expect(o.ok(), await o.text()).toBeTruthy();
  const orc = await o.json();

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto(`/orcamentos/${orc.id}`);
  await expect(page.getByTestId("avisos-cadastro")).toContainText("em espera para vender: Conferir pagamento");
  await semRolagemLateral(page, { referencia: "janela" });
  await page.getByTestId("acoes-pedido").click();
  await page.getByTestId("gerar-venda").click();
  await expect(page).toHaveURL(/\/vendas\//); // sem pedir código
  expect((await get(`/clientes/${cliente}`)).venda_situacao).toBe("em_espera");
});
