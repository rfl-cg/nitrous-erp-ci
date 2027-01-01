// LOJAS-76: as listas de vendas e de orçamentos aceitam «Todas as lojas», dizendo a loja de cada documento, sem mostrar a
// quem não pode; e o Início do celular conta todas as aprovações que a pessoa decide, não só as primeiras.
import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { clienteApi, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const DIA = hoje(); // data-real: a lista abre no mês corrente e o Início mostra o dia de hoje

test("todas as lojas: soma as duas, diz a loja de cada venda e esconde a que a pessoa não pode ver", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vdalojas", empresa: "Vendas Lojas E2E", nome: "Dona das Lojas", base }, info);
  const norte = (await api.post("/lojas", { nome: "Zona Norte" })).id as string;
  const matriz = ((await api.get("/lojas")) as { id: string }[]).find((l) => l.id !== norte)!.id;
  const servico = (await api.post("/servicos", { nome: "Instalação de balcão", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: matriz }, { loja_id: norte }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercadinho Aurora" })).id as string;
  const vender = (quem: Pick<typeof api, "post">, valor: string) => quem.post("/vendas", { cliente_id: cliente, data: DIA, itens: [{ item_id: servico, quantidade: "1", valor_unit: valor }] });
  await vender(api, "10,00");
  const sessao = async (rota: "login" | "refresh", data: Record<string, string>) => {
    const r = await request.post(`${base}/v1/auth/${rota}?modo=token`, { data });
    expect(r.ok(), await r.text()).toBeTruthy();
    return (await r.json()) as { access_token: string; refresh_token: string };
  };
  const { refresh_token } = await sessao("login", { email: api.email, senha: SENHA });
  const { access_token } = await sessao("refresh", { refresh_token, loja_id: norte });
  await vender(clienteApi(request, { Authorization: `Bearer ${access_token}` }, { base }), "25,00");

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/vendas");
  const linhas = page.getByTestId("linha-venda");
  await expect(linhas).toHaveCount(1); // o padrão segue a loja atual

  if (perfil(info).celular) {
    await page.getByRole("button", { name: /^Filtros/ }).click();
    const folha = page.getByRole("dialog", { name: "Filtrar vendas" });
    await folha.getByTestId("filtro-loja").selectOption({ label: "Todas as lojas" });
    await folha.getByRole("button", { name: "Exibir 2 vendas" }).click();
    await expect(page.getByTestId("lista-celular").locator(".cel-topo-sub")).toContainText("Todas as lojas");
    await expect(page.getByTestId("total-da-lista")).toContainText("Total de 2 vendas");
    await expect(page.getByTestId("total-da-lista")).toContainText("35,00");
  } else {
    await page.getByRole("button", { name: /Busca avançada/ }).click();
    await page.getByTestId("filtro-loja").selectOption({ label: "Todas as lojas" });
  }
  await expect(linhas).toHaveCount(2);
  await expect(linhas.filter({ hasText: "Zona Norte" })).toHaveCount(1);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `vendas de todas as lojas (${tema})` });
    await info.attach(`todas-${tema}`, { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
  }
  await aplicarTema(page, "light");

  // quem só tem a matriz não vê a Zona Norte, nem pedindo «todas» pelo endereço
  const grupo = (await api.post("/grupos-acesso", { nome: "Só vendas", permissoes: ["vendas.vendas.ver"] })).id as string;
  const email = `vendedor.${api.email}`;
  await api.post("/funcionarios", { nome: "Vera Vendedora", email, lojas: [matriz], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/vendas?de=${DIA}&ate=${DIA}&loja=todas`);
  await expect(linhas).toHaveCount(1);
  await expect(page.getByText("Zona Norte")).toHaveCount(0);
});

test("o Início do celular conta todas as aprovações que a pessoa decide", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "o Início só muda no celular");
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vdaprovam", empresa: "Aprovações Início E2E", nome: "Dono", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const servico = (await api.post("/servicos", { nome: "Reforma de balcão", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: loja }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Padaria Central" })).id as string;
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "venda", limite: "50", ativo: true });
  for (let i = 0; i < 4; i++) {
    const orc = (await api.post("/orcamentos", { cliente_id: cliente, data: DIA, itens: [{ item_id: servico, quantidade: "1", valor_unit: "100,00" }] })).id as string;
    await api.post("/aprovacoes", { tipo: "venda", alvo_id: orc });
  }
  const grupo = (await api.post("/grupos-acesso", { nome: "Aprovadores", permissoes: ["alcada.aprovar", "alcada.ver", "vendas.orcamentos.ver"] })).id as string;
  const email = `aprovador.${api.email}`;
  await api.post("/funcionarios", { nome: "Ana Aprovadora", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  await expect(page.getByTestId("inicio-aprovacao")).toHaveCount(3);
  await expect(page.getByTestId("inicio-mais-aprovacoes")).toContainText("Mais 1 aprovação");
});
