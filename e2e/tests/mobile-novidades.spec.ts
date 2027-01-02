import { expect, test, type Page } from "@playwright/test";
import { CONSOLE, criarDono, entrarComToken } from "./helpers/console";
import { cadastrarEmpresa } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { abrirContaNoToque } from "./helpers/navegacao";
import { encerrarPesquisaAtiva, idDaEmpresa, publicarNovidade, publicarPesquisa } from "./helpers/novidades";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { travar } from "./helpers/trava";
import { emailUnico } from "./helpers/unico";

// CD-37: no ERP, as novidades na Ajuda (com marca de não lida) e o cartão da pesquisa de satisfação na página inicial.
async function conferir(page: Page, toque: boolean, perfil: string, nome: string) {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    if (toque) await verificaLayout(page);
    else await semRolagemLateral(page, { mensagem: `${nome} (${tema})` });
    await page.screenshot({ path: `test-results/telas/cd37-erp-${perfil}-${nome}-${tema}.png`, animations: "disabled" });
  }
  await aplicarTema(page, "light");
}

test("a pessoa lê a novidade, que deixa de contar, e responde a pesquisa uma única vez", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const marca = `${info.project.name} ${Date.now().toString(36)}`;
  const empresa = `Novidades ${marca}`;

  const page = await (await contextoDoPerfil(browser, info, { desktop: true })).newPage();
  await cadastrarEmpresa(page, empresa, emailUnico("cd37", info), { nome: "Admin Novidades" });

  const console = await (await contextoDoPerfil(browser, info, { baseURL: CONSOLE, desktop: true })).newPage();
  const h = await entrarComToken(console, await criarDono(console, request, info));
  const id = await idDaEmpresa(console.request, h, empresa);
  const longa = "Conciliação bancária automática com importação de extratos e identificação de lançamentos repetidos em várias contas da empresa";
  await publicarNovidade(console.request, h, id, longa, "Importe o extrato e confira.\n\n<script>alert(1)</script>\n" + "SemEspacos".repeat(30));
  await publicarNovidade(console.request, h, id, "Etiquetas", "Nova impressão.");

  const abrirAjuda = async () => {
    if (toque) {
      await abrirContaNoToque(page);
      await page.getByTestId("gaveta-ajuda").click();
    } else {
      await page.getByRole("button", { name: /^Ajuda/ }).click();
    }
    await expect(page.getByRole("heading", { name: /^Ajuda/ })).toBeVisible();
  };

  await page.reload();
  if (toque) {
    await abrirContaNoToque(page);
    await expect(page.getByTestId("gaveta-ajuda")).toContainText("2 não lidas");
    await page.getByTestId("gaveta-ajuda").click();
  } else {
    await expect(page.getByTestId("ajuda-ponto")).toBeVisible();
    await page.getByRole("button", { name: "Ajuda, novidades: 2 não lidas" }).click();
  }
  const novidades = page.getByRole("region", { name: "Novidades" });
  await expect(novidades.getByRole("heading", { name: "Novidades · 2 não lidas" })).toBeVisible();
  await novidades.getByText(longa).click();
  await expect(novidades.getByText("<script>alert(1)</script>")).toBeVisible(); // texto puro: nada é interpretado
  await expect(novidades.getByRole("heading", { name: "Novidades · 1 não lida" })).toBeVisible();
  await conferir(page, toque, info.project.name, "ajuda");
  await page.getByRole("button", { name: "Fechar ajuda" }).click();

  // a leitura fica gravada
  await page.goto("/");
  await abrirAjuda();
  await expect(novidades.getByRole("heading", { name: "Novidades · 1 não lida" })).toBeVisible();
  await page.getByRole("button", { name: "Fechar ajuda" }).click();

  const soltar = await travar("pesquisa", true, info.project.name + "-erp");
  try {
    await encerrarPesquisaAtiva(console.request, h);
    const pergunta = "De 0 a 10, quanto você recomendaria o Nitrous a outra empresa que precisa controlar vendas, estoque, financeiro e notas fiscais em um só lugar?";
    const pesquisa = await publicarPesquisa(console.request, h, id, pergunta);
    const cartao = page.getByRole("form", { name: pergunta });

    // fora da página inicial (venda, caixa e emissão) o cartão não aparece
    await page.goto("/vendas");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(cartao).toHaveCount(0);
    await page.goto("/");
    await expect(cartao).toBeVisible();
    await cartao.getByRole("button", { name: "Enviar resposta" }).click();
    await expect(cartao.getByRole("alert")).toHaveText("Selecione uma nota de 0 a 10.");
    await cartao.getByRole("radio", { name: "9", exact: true }).check();
    await cartao.getByLabel("Comentário (opcional)").fill("Atende bem o dia a dia.");
    await conferir(page, toque, info.project.name, "pesquisa");
    await cartao.getByRole("button", { name: "Enviar resposta" }).click();
    await expect(cartao).toHaveCount(0);
    await expect(page.getByText("Resposta enviada. Obrigado.")).toBeVisible();

    const r = await console.request.get(`${CONSOLE}/v1/plataforma/pesquisas/${pesquisa}/respostas`, { headers: h });
    expect(r.ok(), await r.text()).toBeTruthy();
    expect((await r.json()).itens).toMatchObject([{ empresa, nota: 9, comentario: "Atende bem o dia a dia." }]);

    // outra pesquisa em menos de 90 dias não é pedida à mesma pessoa
    await encerrarPesquisaAtiva(console.request, h);
    await publicarPesquisa(console.request, h, id, "Segunda pergunta do período?");
    const consulta = page.waitForResponse((x) => x.url().endsWith("/v1/conta/pesquisa"));
    await page.reload();
    expect(await (await consulta).json()).not.toHaveProperty("pesquisa");
    await expect(page.getByRole("form", { name: "Segunda pergunta do período?" })).toHaveCount(0);
    await encerrarPesquisaAtiva(console.request, h);
  } finally {
    soltar();
  }
});
