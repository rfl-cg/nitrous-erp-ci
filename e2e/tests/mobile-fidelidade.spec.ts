import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar } from "./helpers/empresa";
import { verificaCaixaNaTela } from "./helpers/layout";
import { abrirRegistro } from "./helpers/cadastro";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";
import { ehCelular } from "./helpers/navegacao";

// data-real-arquivo: a venda de teste entra com a data de hoje (o ganho de pontos conta a partir dela); a asserção não depende do dia
// FID-01: pontos de fidelidade. Regras por loja, aba «Fidelidade» (só leitura) na ficha do cliente e resgate em vale-compra.
// Roda no computador e em todos os perfis de toque; a asserção de layout usa a largura da janela, não o nome do perfil.

test("pontos entram na venda, aparecem na ficha e viram vale-compra", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "fidelidade", empresa: "Fidelidade E2E", nome: "Dono Pontos" }, info);
  const email = api.email;
  const get = api.get;
  const lojas = await get("/lojas");
  const cli = (await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Fidel", razao_social: "Comercial Fidel Ltda", email: emailUnico("cli-fidelidade", info) })).id as string;
  const arroz = (await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] })).id as string;
  // programa desligado por padrão: ligar e vender (R$ 156,00 a 10 pontos por real não é preciso: 1 ponto por R$ 1)
  const cfg = (await get("/fidelidade/config"))[0];
  expect(cfg.ativo).toBe(false);
  await api.put(`/fidelidade/config/${lojas[0].id}`, { ativo: true, pontos_por_real: "10", pontos_resgate: 100, valor_resgate: "5,00", validade_meses: 12, avisar_dias: 30 });
  await api.post("/vendas", { cliente_id: cli, data: hoje(), itens: [{ item_id: arroz, quantidade: "2" }] });
  const saldoApi = (await get(`/clientes/${cli}/fidelidade`)).saldo as number;
  expect(saldoApi).toBeGreaterThanOrEqual(100);

  await entrar(page, email, { aguardarSaida: true });

  // ficha do cliente: aba só de leitura com o saldo
  await page.goto(`/cadastros/clientes/${cli}`);
  await abrirRegistro(page, "Fidelidade", "fidelidade");
  await expect(page.getByTestId("fid-saldo")).toHaveText(saldoApi.toLocaleString("pt-BR"));
  await expect(page.getByRole("button", { name: /Gerar vale/ })).toHaveCount(0);
  await verificaCaixaNaTela(page, ".fid-extrato", { alvos: "button.btn" }); // na ficha só há o extrato (a classe .fid-page é da tela de Fidelidade)

  // tela de Fidelidade: regras por loja e resgate
  await page.goto("/marketing/fidelidade");
  await expect(page.getByRole("heading", { name: "Fidelidade", level: 1 })).toBeVisible();
  await expect(page.getByLabel("Pontos por R$ 1 vendido")).toHaveValue("10.00");
  await expect(page.getByTestId("fid-ativo-desde")).toContainText(/Ativo desde \d{2}\/\d{2}\/\d{4}/);
  await verificaCaixaNaTela(page, ".fid-page", { alvos: "button.btn" });
  const abrir = page.getByRole("button", { name: "Cliente", exact: true });
  if (await abrir.count()) await abrir.click(); // toque: a busca abre numa folha
  await page.getByRole("textbox", { name: "Cliente", exact: true }).fill("Fidel");
  await page.getByRole("option", { name: /Mercado Fidel/ }).first().click();
  await expect(page.getByTestId("fid-saldo")).toHaveText(saldoApi.toLocaleString("pt-BR"));
  await page.getByRole("button", { name: /Gerar vale de/ }).click();
  // CEL-16B: no celular o resgate pergunta antes
  if (await ehCelular(page)) await page.getByRole("dialog", { name: "Gerar o vale-compra?" }).getByRole("button", { name: "Gerar vale", exact: true }).click();
  await expect(page.getByTestId("fid-saldo")).toHaveText((saldoApi - 100).toLocaleString("pt-BR"));
  await verificaCaixaNaTela(page, ".fid-page", { alvos: "button.btn" });

  // o vale existe, com o saldo do bloco, e o livro não passou do que o cliente tinha
  const vales = await get(`/vales-compra?cliente_id=${cli}`);
  expect(vales.items.some((v: { origem: string; saldo: string }) => v.origem === "fidelidade" && v.saldo === "5.00")).toBeTruthy();
  expect((await get(`/clientes/${cli}/fidelidade`)).saldo).toBe(saldoApi - 100);

  // FID-03: na mesclagem os pontos acompanham o cadastro que fica, e o extrato dele diz de onde vieram
  const fica = (await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Que Fica", razao_social: "Comercial Que Fica Ltda" })).id as string;
  await api.post("/clientes/mesclar", { destino_id: fica, origem_id: cli });
  await page.goto(`/cadastros/clientes/${fica}`);
  await abrirRegistro(page, "Fidelidade", "fidelidade");
  await expect(page.getByTestId("fid-saldo")).toHaveText((saldoApi - 100).toLocaleString("pt-BR"));
  await expect(page.locator(".fid-tabela").getByText("Cadastros mesclados").first()).toBeVisible();
  await verificaCaixaNaTela(page, ".fid-extrato", { alvos: "button.btn" });
});

// GRAVA-76: a resposta do resgate se perde depois de o vale existir; tocar de novo devolve o mesmo vale.
test("resgate com resposta perdida: tocar de novo emite um vale só", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "fidrep", empresa: "Resgate Repetido E2E", nome: "Dono Pontos" }, info);
  const get = api.get;
  const loja = (await get("/lojas"))[0].id as string;
  const cli = (await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Repetido", razao_social: "Comercial Repetido Ltda" })).id as string;
  const arroz = (await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] })).id as string;
  await api.put(`/fidelidade/config/${loja}`, { ativo: true, pontos_por_real: "10", pontos_resgate: 100, valor_resgate: "5,00", validade_meses: 12, avisar_dias: 30 });
  await api.post("/vendas", { cliente_id: cli, data: hoje(), itens: [{ item_id: arroz, quantidade: "2" }] });
  const saldo = (await get(`/clientes/${cli}/fidelidade`)).saldo as number;

  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/marketing/fidelidade");
  const abrir = page.getByRole("button", { name: "Cliente", exact: true });
  await expect(page.getByTestId("fid-ativo-desde")).toBeVisible();
  if (await abrir.count()) await abrir.click();
  await page.getByRole("textbox", { name: "Cliente", exact: true }).fill("Repetido");
  await page.getByRole("option", { name: /Mercado Repetido/ }).first().click();
  await expect(page.getByTestId("fid-saldo")).toHaveText(saldo.toLocaleString("pt-BR"));

  const chaves = await perderPrimeiraResposta(page, `/v1/clientes/${cli}/fidelidade/resgatar`);
  const celular = await ehCelular(page);
  const gerar = async () => {
    await page.getByRole("button", { name: /Gerar vale de/ }).click();
    if (celular) await page.getByRole("dialog", { name: "Gerar o vale-compra?" }).getByRole("button", { name: "Gerar vale", exact: true }).click();
  };
  const vales = async () => (await get(`/vales-compra?cliente_id=${cli}`)).items.length as number;
  await gerar();
  await expect.poll(vales).toBe(1);
  // a resposta não chegou, mas o extrato é relido e já mostra o saldo do servidor
  await expect(page.getByTestId("fid-saldo")).toHaveText((saldo - 100).toLocaleString("pt-BR"));
  await expect(page.getByRole("button", { name: /Gerar vale de/ })).toBeEnabled();
  await gerar();
  await expect(page.getByText(/Vale \S+ de .* gerado\./).first()).toBeVisible();

  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
  expect(await vales()).toBe(1);
});
