import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirParteDoItem } from "./helpers/cadastro";

// Quem só tem uma das lojas: o preço padrão (da empresa) se edita como sempre; o de uma tabela que também vale em outra loja
// fica travado na ficha, e salvar o produto não mexe nele.
test("ficha de quem só tem uma loja: preço padrão editável, tabela de outra loja travada", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("tab-loja", info);
  await cadastrarEmpresa(page, "Mercado Duas Lojas", email, { nome: "Admin Lojas" });
  const { get, post } = await apiLogada(page.request, email);
  const lojaA = (await get("/lojas"))[0].id;
  const lojaB = (await post("/lojas", { nome: "Filial B" })).id;
  const atacado = (await post("/tabelas-preco", { nome: "Atacado", lojas: [lojaA, lojaB] })).id;
  const padrao = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const produto = (
    await post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaA }], precos: [{ tabela_id: padrao, valor: "20,00" }, { tabela_id: atacado, valor: "15,00" }] })
  ).id;
  const grupo = (await post("/grupos-acesso", { nome: "Gerente da loja", permissoes: ["itens.produtos.ver", "itens.produtos.editar", "relatorios.custos.ver"] })).id;
  const gerente = emailUnico("tab-loja-gerente", info);
  await post("/funcionarios", { nome: "Gerente Loja", email: gerente, lojas: [lojaA], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });

  await entrar(page, gerente, { aguardarSaida: true });
  await page.goto(`/itens/produtos/${produto}/editar`);
  await abrirParteDoItem(page, "Preços"); // CEL-09B: no celular o cadastro é em partes
  const precoPadrao = page.getByTestId("preco-Varejo");
  const precoAtacado = page.getByTestId("preco-Atacado");
  await expect(precoPadrao).toBeEditable();
  await expect(precoAtacado).toBeDisabled();
  await expect(precoAtacado).toHaveValue(/^15,00/);
  await precoPadrao.fill("22,00");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await page.getByTestId("salvar").click();
  await expect
    .poll(async () => {
      const { precos } = (await get(`/produtos/${produto}`)) as { precos: { tabela_id: string; valor: string }[] };
      return [padrao, atacado].map((t) => precos.find((p) => p.tabela_id === t)?.valor).join(" ");
    })
    .toBe("22.00 15.00");
});
