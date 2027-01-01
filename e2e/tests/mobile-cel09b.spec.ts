import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirParteDoItem } from "./helpers/cadastro";
import { entrar, SENHA } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-09B: cadastro em partes, foto por variação, reajuste, promoção, etiquetas e permissões no celular.
// A foto por variação roda em todos os perfis (é a única mudança do computador); o resto é a vista do celular.

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("variação: foto própria, foto do produto quando não há e exclusão", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "cel09b-var", empresa: "Variação Foto E2E", nome: "Dono Variação", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const produto = await post("/produtos", {
    nome: "Camiseta com variação", unidade_id: unidade, custo: "5,00", despesas_acessorias: "0", possui_variacoes: true,
    lojas: [{ loja_id: loja, atual: "0" }],
    variacoes: [{ variacao: "Azul", estoque: [{ loja_id: loja, atual: "1" }] }, { variacao: "Verde", estoque: [{ loja_id: loja, atual: "1" }] }],
  });
  const idsDasFotos = async (nome: string) => {
    const x = (await get(`/produtos/${produto.id}`)).variacoes.find((v: { variacao: string }) => v.variacao === nome);
    return ((x?.fotos_proprias ?? []) as { id: string }[]).map((f) => f.id);
  };
  const proprias = async (nome: string) => (await idsDasFotos(nome)).length;

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/itens/produtos/${produto.id}/editar`);
  await abrirParteDoItem(page, "Variações");
  const fotos = page.getByTestId("foto-variacao");
  await expect(fotos).toHaveCount(2);
  await expect(fotos.first()).toHaveAttribute("data-propria", "0");

  await page.getByLabel("Adicionar foto da variação Azul").setInputFiles({ name: "azul.png", mimeType: "image/png", buffer: PNG });
  await expect(page.getByLabel("Alterar foto da variação Azul")).toBeAttached();
  await expect.poll(() => proprias("Azul")).toBe(1);
  expect(await proprias("Verde")).toBe(0);
  await semRolagemLateral(page);

  // alterar troca a foto: a variação continua com uma só
  const [primeira] = await idsDasFotos("Azul");
  await page.getByLabel("Alterar foto da variação Azul").setInputFiles({ name: "azul-2.png", mimeType: "image/png", buffer: PNG });
  await expect.poll(async () => { const agora = await idsDasFotos("Azul"); return agora.length === 1 && agora[0] !== primeira; }).toBe(true);

  await page.getByRole("button", { name: "Excluir a foto da variação Azul" }).click();
  await expect.poll(() => proprias("Azul")).toBe(0);
  await expect(page.getByLabel("Adicionar foto da variação Azul")).toBeAttached();

  // variação nova: a foto escolhida espera o «Salvar» e vai para a variação criada
  await page.getByRole("button", { name: "Variação manual" }).click();
  await page.getByLabel("Variação 3", { exact: true }).fill("Rosa");
  await page.getByLabel("Adicionar foto da variação Rosa").setInputFiles({ name: "rosa.png", mimeType: "image/png", buffer: PNG });
  await expect(page.getByLabel("Alterar foto da variação Rosa")).toBeAttached();
  await page.getByTestId("salvar").click();
  await expect.poll(() => proprias("Rosa")).toBe(1);
});

test("cadastro em partes: produto novo, erro em outra parte e aparelho girado", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "as partes existem só no celular");
  test.setTimeout(TEMPO.fluxo);
  const { email, get } = await empresaPorApi(request, { prefixo: "cel09b-partes", empresa: "Partes Item E2E", nome: "Dono Partes", base }, info);
  await entrar(page, email, { exato: true, aguardarSaida: true });

  await page.goto("/itens/produtos/novo");
  await page.getByTestId("nome").fill("Produto em partes");
  await page.getByLabel("Custo", { exact: true }).fill("10,00");
  await page.getByTestId("preco-celular").fill("8,00");
  await expect(page.getByText("Preço inferior ao custo")).toBeVisible();
  await page.getByTestId("preco-celular").fill("15,00");
  await semRolagemLateral(page);

  // girado, a tela passa a ser a do computador; o digitado continua nas duas
  await page.setViewportSize({ width: 844, height: 390 });
  await expect(page.getByTestId("item-form-celular")).toHaveCount(0);
  await expect(page.getByTestId("nome")).toHaveValue("Produto em partes");
  await page.setViewportSize(info.project.use.viewport!);
  await expect(page.getByTestId("item-form-celular")).toBeVisible();
  await expect(page.getByTestId("nome")).toHaveValue("Produto em partes");

  await page.getByTestId("salvar").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Produto em partes");
  const lista = await get("/produtos?per_page=10");
  const id = lista.items[0].id as string;

  // o erro do servidor abre a parte do campo e a marca
  await page.goto(`/itens/produtos/${id}/editar`);
  await abrirParteDoItem(page, "Detalhes");
  await page.getByPlaceholder("Aparece na loja virtual e nos orçamentos").fill("Descrição do produto");
  await abrirParteDoItem(page, "Dados gerais");
  await page.getByTestId("nome").fill("");
  await abrirParteDoItem(page, "Preços");
  await page.getByTestId("salvar").click();
  await expect(page.getByRole("tab", { name: /Dados gerais/ })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tab", { name: /Dados gerais \(há campo a corrigir\)/ })).toBeVisible();
  await expect(page.getByText("Informe o nome.")).toBeVisible();
});

test("reajuste e etiquetas no celular: antes e depois, cancelar e quantidade por produto", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "vista do celular");
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "cel09b-reaj", empresa: "Reajuste Cancelar E2E", nome: "Dona Cancelar", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const produto = await post("/produtos", { nome: "Sabão Cancelar", unidade_id: unidade, custo: "5,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "3" }], precos: [{ tabela_id: tabela, valor: "20,00" }] });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/itens/reajuste-precos");
  await page.getByTestId("reajuste-valor").fill("10");
  await page.getByTestId("reajuste-ver-previa").click();
  const linha = page.getByTestId("reajuste-linha").filter({ hasText: "Sabão Cancelar" });
  await expect(linha).toContainText("20,00");
  await expect(linha).toContainText("22,00");
  await semRolagemLateral(page);
  await page.getByTestId("reajuste-aplicar").click();
  // a confirmação diz a tabela e as lojas que a tabela lista
  await expect(page.getByRole("dialog")).toContainText(/na tabela [^,]+, da loja /);
  await expect(page.getByRole("dialog")).not.toContainText("todas as lojas");
  await page.getByRole("dialog").getByRole("button", { name: "Cancelar" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect((await get(`/produtos/${produto.id}`)).precos[0].valor).toBe("20.00");

  // etiquetas: a quantidade do produto vai para o botão de imprimir
  await page.goto("/itens/etiquetas");
  const quantidade = page.getByLabel("Quantidade de etiquetas de Sabão Cancelar");
  await expect(page.getByTestId("imprimir-etiquetas")).toBeDisabled();
  await expect(page.getByRole("list", { name: "Gerar etiquetas" })).toContainText("Cadastrado em");
  await quantidade.fill("2");
  await expect(page.getByTestId("imprimir-etiquetas")).toContainText("Imprimir 2 etiquetas");
  await semRolagemLateral(page);
});

test("promoção digitada pede confirmação antes de descartar", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "vista do celular");
  test.setTimeout(TEMPO.fluxo);
  const { email } = await empresaPorApi(request, { prefixo: "cel09b-promo", empresa: "Promoção Descartar E2E", nome: "Dono Descartar", base }, info);
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/itens/produtos");
  await page.goto("/itens/promocoes");
  await page.getByTestId("nova-promocao").click();
  const nome = page.getByLabel("Nome", { exact: true });
  const continuar = page.getByRole("button", { name: "Continuar editando", exact: true });
  await nome.fill("Semana de teste");

  // o «voltar» do aparelho pergunta; continuar deixa a janela e o endereço como estavam, quantas vezes for
  await page.goBack();
  await continuar.click();
  await expect(continuar).toHaveCount(0);
  await expect(nome).toHaveValue("Semana de teste");
  await expect(page).toHaveURL(/\/itens\/promocoes/);
  await page.goBack();
  await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
  await expect(nome).toHaveCount(0);
  await expect(page).toHaveURL(/\/itens\/promocoes/);
  await expect(page.getByTestId("nova-promocao")).toBeVisible();
  await semRolagemLateral(page);

  // o histórico não ficou com entrada sobrando: um «voltar» a mais chega à tela anterior
  await page.goBack();
  await expect(page).toHaveURL(/\/itens\/produtos$/);
});

test("preços dos concorrentes: quem só consulta não envia encarte nem muda o teto", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "vista do celular");
  test.setTimeout(TEMPO.fluxo);
  const dono = await empresaPorApi(request, { prefixo: "cel09b-perm", empresa: "Consulta Preços E2E", nome: "Dono Consulta", base }, info);
  const loja = (await dono.get("/lojas"))[0].id as string;
  const grupo = await dono.post("/grupos-acesso", { nome: "Consulta de preços", permissoes: ["precos.concorrentes.ver"] });
  const email = "consulta." + dono.email;
  await dono.post("/funcionarios", { nome: "Consulta", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/itens/precos-concorrentes");
  await expect(page.getByRole("heading", { level: 1, name: "Preços dos concorrentes" })).toBeVisible();
  await expect(page.getByTestId("precos-sem-ligacao")).toBeVisible();
  await expect(page.getByTestId("precos-enviar")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Teto de IA" })).toHaveCount(0);
  await semRolagemLateral(page);
});
