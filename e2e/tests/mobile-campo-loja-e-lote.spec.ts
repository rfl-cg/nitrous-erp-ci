import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, emailUnico, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { guardado } from "./helpers/pedido-passos";
import { TEMPO } from "./helpers/tempos";
import { barraDoCampo, ehCelular } from "./helpers/navegacao";
import { pedirNoTopo } from "./helpers/troca-loja";

// CAMPO-02: no Modo vendedor, a troca para uma loja sem acesso avisa sem derrubar a sessão; e o lote vencido de produto que bloqueia
// vencido não conta como saldo, com o sinal (servidor) e sem ele (catálogo do aparelho).

test("trocar para a loja que perdeu o acesso avisa e a sessão segue", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { get, post, put } = await empresaPorApi(request, { prefixo: "campoloja", empresa: "Campo Loja", nome: "Dono Loja", base }, info);
  const lojaA = (await get("/lojas"))[0].id as string;
  const lojaB = (await post("/lojas", { nome: "Filial Sem Acesso", cnpj: "11222333000181" })).id as string;
  const grupo = ((await get("/grupos-acesso")) as { id: string; nome: string }[]).find((g) => g.nome === "Vendedor")!.id;
  const email = emailUnico("campoloja.vend", info);
  const ficha = { nome: "Vânia Vendedora", email, lojas: [lojaA, lojaB], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } };
  const id = (await post("/funcionarios", ficha)).id as string;

  await entrar(page, email, { aguardarSaida: true });
  await page.goto("/campo");
  await expect(page.getByTestId("campo-atualizar")).toBeVisible();
  await put(`/funcionarios/${id}`, { ...ficha, lojas: [lojaA], acesso: { permitir: true, grupo_id: grupo } });
  await expect(barraDoCampo(page)).toBeVisible();
  // no celular a loja fica na conta do Menu (CEL-01)
  if (await ehCelular(page)) await pedirNoTopo(page, "Filial Sem Acesso");
  else {
    await page.getByTestId("campo-mais").click();
    await page.getByRole("dialog", { name: "Mais" }).getByRole("button", { name: /Filial Sem Acesso/ }).click();
  }
  await expect(page.locator(".toast.erro").filter({ hasText: "Você não tem acesso a esta loja." })).toBeVisible();
  await expect(page.getByTestId("campo-sessao-encerrada")).toHaveCount(0);
  await expect(page).toHaveURL(/\/campo$/);
});

test("lote vencido não vale como saldo no campo, com sinal e sem sinal", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "campovenc", empresa: "Campo Vencido", nome: "Dono Vencido", base }, info);
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const produto = (nome: string, extra: Record<string, unknown> = {}) => post("/produtos", { nome, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10,00" }], lojas: [{ loja_id: lojaId, atual: "0" }], ...extra });
  const vencido = await produto("Iogurte Vencido", { controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true } });
  const bom = await produto("Iogurte Bom");
  const entrada = (item: string, quantidade: string, extra: Record<string, unknown> = {}) => post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: item, quantidade, ...extra }] });
  await entrada(vencido.id, "7", { lote: "L-VENC", validade: "2020-01-01" });
  await entrada(bom.id, "20");
  await post(`/produtos/${vencido.id}/alternativos`, { alternativo_id: bom.id });

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/campo");
  const linha = page.getByTestId("campo-produto").filter({ hasText: "Iogurte Vencido" });
  const comEstoque = page.getByTestId("campo-com-estoque");
  const conferir = async () => {
    // o saldo de 7 está todo vencido: a linha oferece o substituto e sai do «Com estoque»
    await expect(linha.getByTestId("alt-chip")).toContainText("Alternativas com saldo (1)");
    await page.getByRole("button", { name: "Abrir Iogurte Vencido" }).click();
    const folha = page.getByRole("dialog", { name: "Iogurte Vencido" });
    await expect(folha.getByTestId("campo-folha-estoque")).toContainText("vencido"); // o dono vê o que há na loja e quanto venceu
    await page.keyboard.press("Escape");
    await expect(folha).toBeHidden();
    await comEstoque.click();
    await expect(page.getByTestId("campo-produto").filter({ hasText: "Iogurte Bom" })).toBeVisible();
    await expect(linha).toHaveCount(0);
    await comEstoque.click();
    await expect(linha).toBeVisible();
  };
  await conferir();
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page);
  }
  await aplicarTema(page, "light");

  // sem a resposta do servidor (como sem sinal), a conta sai do catálogo do aparelho
  await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(2);
  let cortadas = 0;
  await page.route(/\/v1\/(campo\/catalogo|produtos\/[^/]+\/alternativas-com-saldo)/, (route) => (cortadas++, route.abort("internetdisconnected")));
  await page.reload();
  await conferir();
  expect(cortadas).toBeGreaterThan(0);
});
