import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { formaDePagamento } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirParte } from "./helpers/cadastro";

// CRED-02: rede de clientes. A filial escolhe a matriz no cadastro, a ficha mostra o limite compartilhado e a venda da filial
// é barrada pelo limite da matriz. Roda no computador e nos perfis de toque (aviso legível em 360 px, sem rolagem lateral).

test("rede de clientes: matriz no cadastro, aviso na ficha e venda barrada pelo limite compartilhado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "rede", empresa: "Rede Credito E2E", nome: "Dono Rede", base }, info);
  const { email, get, post, resposta } = api;
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id as string; // produto: o preço vem da tabela (valor_venda só vale para serviço)
  const item = (await post("/produtos", { nome: "Arroz da rede", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "100,00" }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string;
  const boleto = await formaDePagamento(api, "boleto");
  const matriz = (await post("/clientes", { tipo_pessoa: "PJ", nome: "Rede Matriz E2E", limite_credito: "150.00" })).id as string;
  const filial = (await post("/clientes", { tipo_pessoa: "PJ", nome: "Rede Filial E2E" })).id as string;
  const vender = (cliente: string) => resposta("POST", "/vendas", { cliente_id: cliente, data: hoje(), itens: [{ item_id: item, quantidade: "1", valor_unit: "100,00" }], parcelas: [{ vencimento: "2099-01-10", valor: "100,00", forma_id: boleto }] });
  expect((await vender(matriz)).status()).toBe(201);

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // cadastro da filial: escolhe a matriz
  await page.goto(`/cadastros/clientes/${filial}/editar`);
  await abrirParte(page, "Crédito"); // CEL-04: no celular o formulário é por partes
  const abrir = page.getByRole("button", { name: "Matriz (limite compartilhado)" });
  const campo = page.getByRole("textbox", { name: "Matriz (limite compartilhado)" });
  await expect(abrir.or(campo).first()).toBeVisible(); // espera a ficha: no toque o campo é um botão que abre a busca
  if (await abrir.isVisible()) await abrir.click();
  await campo.fill("Rede Matriz");
  await page.getByRole("option", { name: /Rede Matriz/ }).first().click(); // só a sugestão da busca: a ficha tem <select> com <option>
  await expect(page.getByTestId("matriz-escolhida")).toContainText("Rede Matriz E2E");
  const remover = await page.getByRole("button", { name: "Remover matriz" }).boundingBox();
  if (info.project.use.isMobile || (page.viewportSize()?.width ?? 1280) < 900) conferirAlturaDeToque(remover!.height);
  await semRolagemLateral(page);
  await page.getByRole("button", { name: /Salvar/ }).first().click();
  await expect.poll(async () => (await get(`/clientes/${filial}`)).matriz_id).toBe(matriz);

  // ficha: aviso do limite compartilhado, legível e sem estourar a tela
  await page.goto(`/cadastros/clientes/${filial}`);
  const aviso = page.getByTestId("rede-aviso");
  await expect(aviso).toContainText("Rede Matriz E2E");
  await expect(aviso).toContainText(/usado R\$\s*100,00 de R\$\s*150,00/);
  await semRolagemLateral(page);

  // a venda da filial estoura o limite da matriz
  const bloqueada = await vender(filial);
  expect(bloqueada.status()).toBe(409);
  expect(await bloqueada.text()).toContain("excede o limite de crédito");
});
