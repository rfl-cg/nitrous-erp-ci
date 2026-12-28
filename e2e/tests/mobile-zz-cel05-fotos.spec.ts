import { test, expect, type Page } from "@playwright/test";
import { escolherClienteCelular } from "./helpers/pedido-passos";
import { cadastrarEmpresa, emailsUnicos, apiLogada } from "./helpers/empresa";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { respostaProblema } from "./helpers/falhar-rota";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout } from "./helpers/layout";

// TEMPORÁRIO (CEL-05): contagem de toques, capturas e conferência de layout no celular. Falha no fim de propósito para subir as imagens.
test("toques e capturas do pedido no celular", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(900_000));
  test.skip(!perfil(info).celular, "só no celular");
  const largura = perfil(info).largura;
  const emails = emailsUnicos("fotos", info);
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, "Empresa Capturas", emails("admin"), { nome: "Admin Capturas" });
  const { get, post, cabecalho } = await apiLogada(page.request, emails("admin"));
  const lojaId = (await get("/lojas"))[0].id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao).id;
  const estoque = (atual: string) => [{ loja_id: lojaId, atual }];
  const grupo = await post("/grupos-produtos", { nome: "Mercearia" });
  const longo = "Biscoito recheado sabor chocolate com avelã e cobertura ao leite, pacote econômico 1,2 kg";
  const produto = (nome: string, valor: string) => post("/produtos", { nome, custo: "3,00", grupo_id: grupo.id, precos: [{ tabela_id: tabela, valor }], lojas: estoque("500") });
  await produto("Arroz tipo 1 5 kg", "27.90");
  await produto("Feijão carioca 1 kg", "8.49");
  await produto(longo, "14.90");
  await post("/produtos", { nome: "Refrigerante 2 L", custo: "3,00", grupo_id: grupo.id, precos: [{ tabela_id: tabela, valor: "9.90" }], possui_variacoes: true, variacoes: [{ variacao: "Guaraná", estoque: estoque("90") }, { variacao: "Laranja", estoque: estoque("90") }], lojas: estoque("0") });
  const outro = await post("/grupos-produtos", { nome: "Zz Equipamentos com nome de grupo bem comprido" });
  await post("/produtos", { nome: "Câmara fria", custo: "3,00", grupo_id: outro.id, precos: [{ tabela_id: tabela, valor: "1234567.89" }], lojas: estoque("2") });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Mercado Bom Preço", documento: "52998224725" });
  const nomeLongo = "Comercial de Alimentos e Bebidas Nossa Senhora da Conceição Aparecida do Vale do Paraíba Ltda";
  await post("/clientes", { tipo_pessoa: "PF", nome: nomeLongo, documento: "12345678909" });
  expect(cabecalho).toBeTruthy();

  const problemas: string[] = [];
  const foto = async (nome: string, temas = ["light", "dark"]) => {
    await semEsqueleto(page);
    await expect(page.locator(".spinner")).toHaveCount(0);
    await assentar(page);
    for (const tema of temas) {
      await aplicarTema(page, tema);
      await info.attach(`${largura}-${nome}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
    }
    await aplicarTema(page, "light");
    for (const p of await medirLayout(page, { navegacao: ".cel-topo-bt, .cel-rodape .btn, .cp-add, .cp-stp button, .cc-abre, .cc-grupo, .cc-forma, .cp-chip, .cc-alterar" })) problemas.push(`${nome}: ${p}`);
  };
  const ampliar = () =>
    page.evaluate(() => {
      const medidas = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
      for (const [el, px] of medidas) el.style.fontSize = `${px * 2}px`;
    });
  const fotoAmpliada = async (nome: string) => {
    await ampliar();
    await foto(`${nome}-200`, ["light"]);
    // desfaz a ampliação: sem isto as capturas seguintes saem com a letra dobrada
    await page.evaluate(() => { for (const el of document.querySelectorAll<HTMLElement>("body *")) el.style.fontSize = ""; });
  };

  // contagem de toques: 5 produtos (3 simples e 2 variações do mesmo produto), cliente, pagamento e envio
  let toques = 0;
  const tocar = async (alvo: ReturnType<Page["locator"]>, o_que: string) => {
    await alvo.click();
    toques++;
    console.log(`TOQUE ${toques}: ${o_que}`);
  };
  await page.goto("/campo");
  await foto("catalogo-vazio-de-pedido");
  await tocar(page.getByRole("button", { name: "Adicionar Arroz tipo 1 5 kg" }), "+ arroz");
  await tocar(page.getByRole("button", { name: "Adicionar Feijão carioca 1 kg" }), "+ feijão");
  await tocar(page.getByRole("button", { name: `Adicionar ${longo}` }), "+ biscoito");
  await tocar(page.getByRole("button", { name: "Selecionar variação de Refrigerante 2 L" }), "abrir variações");
  await tocar(page.getByRole("button", { name: "Adicionar Refrigerante 2 L Guaraná" }), "+ guaraná");
  await tocar(page.getByRole("button", { name: "Adicionar Refrigerante 2 L Laranja" }), "+ laranja");
  await foto("catalogo");
  await tocar(page.getByTestId("rodape-tarefa").getByRole("button", { name: "Selecionar cliente" }), "selecionar cliente");
  await tocar(page.getByTestId("campo-cliente-linha").filter({ hasText: "Mercado Bom Preço" }), "cliente");
  await tocar(page.getByTestId("campo-pag-forma-boleto"), "boleto");
  await tocar(page.getByRole("button", { name: "Revisar pedido" }), "revisar");
  await expect(page.getByTestId("campo-frase")).toBeVisible();
  await foto("revisao");
  await tocar(page.getByTestId("rodape-tarefa").getByRole("button", { name: "Enviar pedido" }), "enviar");
  await expect(page.getByRole("heading", { name: "Pedido enviado" })).toBeVisible();
  console.log(`TOTAL DE TOQUES (${largura}): ${toques}`);
  await foto("enviado");
  await fotoAmpliada("enviado");

  // vazio
  await page.goto("/campo/pedido");
  await foto("cliente-sem-itens");
  await page.getByRole("button", { name: /^Itens do pedido/ }).first().click();
  await foto("itens-vazio", ["light"]);

  // valores grandes, nomes longos e 200%
  await page.goto("/campo");
  await page.getByTestId("campo-grupo").filter({ hasText: "Zz" }).click();
  await page.getByRole("button", { name: "Adicionar Câmara fria" }).click();
  await foto("catalogo-valor-grande");
  await fotoAmpliada("catalogo-valor-grande");
  await page.goto("/campo/pedido?passo=cliente");
  await foto("cliente");
  await fotoAmpliada("cliente");
  await page.goto("/campo/pedido?passo=cliente");
  await escolherClienteCelular(page, nomeLongo);
  await foto("pagamento-sem-forma");
  await page.getByTestId("campo-pag-forma-boleto").click();
  await foto("pagamento-boleto");
  await page.getByTestId("campo-pag-alterar").click();
  await page.getByTestId("campo-parcelas-qtd").fill("3");
  await page.getByTestId("campo-parcelas-entrada").check();
  await foto("parcelas");
  await fotoAmpliada("parcelas");
  await page.getByTestId("campo-parcelas-confirmar").click();
  await foto("pagamento-com-entrada");
  await fotoAmpliada("pagamento-com-entrada");
  await page.goto("/campo/revisar");
  await expect(page.getByTestId("campo-frase")).toBeVisible();
  await foto("revisao-grande");
  await fotoAmpliada("revisao-grande");
  await page.goto("/campo/revisar");
  await expect(page.getByTestId("campo-frase")).toBeVisible();
  await page.getByTestId("campo-topo-pedido").or(page.getByRole("button", { name: /^Itens do pedido/ })).first().click();
  await foto("itens-grande");
  await fotoAmpliada("itens-grande");

  // sem conexão
  await page.goto("/campo/revisar");
  await expect(page.getByTestId("campo-frase")).toBeVisible();
  await ctx.setOffline(true);
  await foto("revisao-sem-conexao");
  await ctx.setOffline(false);

  // erro
  await page.route("**/v1/campo/catalogo**", (r) => r.fulfill(respostaProblema(500)));
  await page.route("**/v1/campo/formas**", (r) => r.fulfill(respostaProblema(500)));
  await page.goto("/campo/pedido");
  await foto("pagamento-erro");

  for (const p of problemas) console.log(`LAYOUT ${largura} ${p}`);
  await ctx.close();
  expect(1, "falha proposital para subir as capturas").toBe(2);
});
