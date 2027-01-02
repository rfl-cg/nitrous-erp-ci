import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { hoje as hojeBR } from "./datas";
import { TEMPO } from "./helpers/tempos";

// ENT-04: a lista de separação da carga: itens das vendas somados por produto, paradas da última para a primeira, marcar como separado
// (a separação que já existia), versão A4 e térmica 80 mm. Roda também nos perfis de toque: sem rolagem lateral e alvos de 44 px.

test("lista de separação da carga: soma por produto, ordem inversa, marcar e térmica", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const minimo = isMobile ? 44 : 0;
  const email = emailUnico("ent.sep", info);
  await cadastrarEmpresa(page, "Entregas Separacao E2E", email, { nome: "Admin Separa" });
  const { get, post } = await apiLogada(page.request, email);

  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await post("/produtos", { nome: "Feijão Separação", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
  const formas = (await get("/formas-pagamento")) as { id: string }[];
  const hoje = hojeBR();
  const venda = async (nome: string, qtd: string, valor: string) => {
    const cli = (await post("/clientes", { tipo_pessoa: "PF", nome, enderecos: [{ principal: true, logradouro: "Rua Alfa", numero: "10", bairro: "Barra", cidade: "Salvador", uf: "BA" }] })).id as string;
    return (await post("/vendas", { cliente_id: cli, data: hoje, itens: [{ item_id: item, quantidade: qtd }], parcelas: [{ vencimento: hoje, valor, forma_id: formas[0]!.id }] })).id as string;
  };
  const v1 = await venda("Cliente Primeira Parada", "2", "20,00");
  const v2 = await venda("Cliente Segunda Parada", "3", "30,00");
  const func = (await post("/funcionarios", { nome: "Diego Separa", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  const carga = await post("/entregas", { entregador_id: func, paradas: [{ pedido_id: v1 }, { pedido_id: v2 }] });

  // os botões da carga (gestor) abrem a mesma página, A4 e térmica, em outra aba
  await page.goto("/vendas/entregas");
  await page.getByTestId("entrega-linha").first().click();
  const [aba] = await Promise.all([page.context().waitForEvent("page"), page.getByTestId("entrega-lista-separacao").click()]);
  await aba.waitForURL(/\/imprimir\/separacao\?id=.*formato=a4/);
  await aba.close();
  const [abaT] = await Promise.all([page.context().waitForEvent("page"), page.getByTestId("entrega-lista-termica").click()]);
  await abaT.waitForURL(/formato=termico/);
  await abaT.close();
  await page.addInitScript(() => { (window as unknown as { __imp: number }).__imp = 0; window.print = () => { (window as unknown as { __imp: number }).__imp++; }; });
  await page.goto(`/imprimir/separacao?id=${carga.id}&formato=a4`);
  const lista = page.getByTestId("lista-separacao");
  await expect(lista).toBeVisible();
  await expect(page.getByTestId("lista-produto")).toHaveCount(1); // as duas vendas somam num produto só
  await expect(page.getByTestId("lista-produto")).toContainText("5");
  await expect(page.getByTestId("lista-parada").first()).toContainText("Parada 2"); // a última parada é carregada primeiro
  await expect(page.getByTestId("lista-parada").nth(1)).toContainText("Parada 1");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  // marcar o produto como separado usa a separação existente: a carga fica pronta
  await page.getByRole("checkbox", { name: /Separado: Feijão/ }).check();
  await expect(page.getByRole("checkbox", { name: /Separado: Feijão/ })).toBeChecked();
  await expect.poll(async () => (await get(`/entregas/${carga.id}`)).status).toBe("pronta");
  // no toque (inclui o tablet de 1024 px, que não é isMobile) a lista não abre a impressão sozinha
  if (!perfil(info).toque) expect(await page.evaluate(() => (window as unknown as { __imp: number }).__imp)).toBe(1); // marcar não imprime de novo

  // térmica 80 mm
  await page.goto(`/imprimir/separacao?id=${carga.id}&formato=termico`);
  await expect(page.getByTestId("lista-separacao")).toBeVisible();
  await expect(page.getByTestId("lista-separacao")).toContainText("CARREGAR NESTA ORDEM");
  await semRolagemLateral(page);
});
