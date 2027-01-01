import { expect, test } from "@playwright/test";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { verificaCaixaNaTela } from "./helpers/layout";
import { SENHA } from "./helpers/empresa";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// CRM-G13: jornadas por gatilho (Marketing). A tela só desenha a regra e liga/desliga; o disparo diário é do servidor (testado em Go com datas
// fixas), então este spec não depende da data de hoje.
const segredo = process.env.E2E_MARKETING_WEBHOOK;

test("cria, ativa e desativa uma jornada por gatilho", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.skip(!segredo, "A pilha precisa do envio de marketing de teste (Mailpit): sem ele a jornada não liga.");
  test.setTimeout(TEMPO.outro(100_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  if (!hasTouch) await page.setViewportSize({ width: 1366, height: 900 });
  const sufixo = `${Date.now()}-${info.project.name}`;
  try {
    const conta = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=cookie", { data: {
      empresa: "Jornadas E2E", nome: "Admin", email: `mk-jornada-${sufixo}@nitrous.test`, senha: SENHA,
    } });
    expect(conta.ok(), await conta.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await conta.json()).access_token}` };
    const acesso = await page.request.post("/v1/primeiro-acesso/encerrar", { headers, data: { acao: "dispensar" } });
    expect(acesso.ok(), await acesso.text()).toBeTruthy();
    const modelo = await page.request.post("/v1/marketing/campanhas", { headers, data: {
      nome: "Modelo E2E", assunto: "Um presente para você", combinar: "e", condicoes: [],
      blocos: [{ tipo: "texto", texto: "Olá, {{primeiro_nome}}!" }],
    } });
    expect(modelo.ok(), await modelo.text()).toBeTruthy();

    await page.goto("/marketing/jornadas");
    await expect(page.getByRole("heading", { name: "Jornadas por gatilho", level: 1 })).toBeVisible();
    await expect(page.getByText("Nenhuma jornada encontrada.")).toBeVisible();
    await verificaCaixaNaTela(page, ".mk-jornadas", { larguras: [1366, 1920] });

    // CEL-16B: no celular o formulário abre numa folha (os botões ficam no pé dela) e a linha abre o detalhe
    const celular = await ehCelular(page);
    await page.getByRole("button", { name: "Nova jornada" }).click();
    const form = page.getByRole("form", { name: "Nova jornada" });
    const folhaNova = page.getByRole("dialog", { name: "Nova jornada" });
    await form.getByLabel("Nome").fill("Pós-venda E2E");
    await form.getByLabel("Gatilho").selectOption({ label: "Pós-venda (dias depois da compra)" });
    await form.getByLabel("Dias depois da compra", { exact: true }).fill("7");
    await form.getByLabel("Promoção modelo").selectOption({ label: "Modelo E2E" });
    await verificaCaixaNaTela(page, ".mk-jornadas", { larguras: [1366, 1920] });
    await (celular ? folhaNova : form).getByRole("button", { name: "Salvar jornada" }).click();
    await expect(page.getByText("Jornada criada desativada. Ative quando estiver pronta.")).toBeVisible();

    const linha = page.getByRole("listitem").filter({ hasText: "Pós-venda E2E" });
    const detalhe = page.getByRole("dialog", { name: "Pós-venda E2E" });
    const situacao = (nome: string) => (celular ? page.getByTestId("linha-jornada") : linha).getByText(nome, { exact: true });
    const alternar = async (verbo: "Ativar" | "Desativar") => {
      if (celular) await page.getByTestId("linha-jornada").getByRole("button").click();
      await (celular ? detalhe : linha).getByRole("button", { name: verbo, exact: true }).click();
      await page.getByRole("dialog", { name: `${verbo} a jornada?` }).getByRole("button", { name: verbo, exact: true }).click();
    };
    await expect(linha.getByText("7 dias depois da compra")).toBeVisible();
    await expect(situacao("Desativada")).toBeVisible();
    if (celular) await linha.getByRole("button").click();
    await expect((celular ? detalhe : linha).getByText("Participantes", { exact: true }).locator("..").locator("dd")).toHaveText("0");
    if (celular) {
      await detalhe.getByRole("button", { name: "Fechar", exact: true }).click();
      await expect(detalhe).toHaveCount(0);
    }
    await verificaCaixaNaTela(page, ".mk-jornadas", { larguras: [1366, 1920] });

    await alternar("Ativar");
    await expect(situacao("Ativa")).toBeVisible();
    const ativas = await page.request.get("/v1/marketing/jornadas?ativa=sim", { headers });
    expect((await ativas.json()).total).toBe(1);
    await verificaCaixaNaTela(page, ".mk-jornadas", { larguras: [1366, 1920] });

    await alternar("Desativar");
    await expect(situacao("Desativada")).toBeVisible();

    // a jornada de aniversário não pede dias
    await page.getByRole("button", { name: "Nova jornada" }).click();
    const outra = page.getByRole("form", { name: "Nova jornada" });
    await expect(outra.getByLabel("Gatilho")).toHaveValue("aniversario");
    await expect(outra.getByLabel("Dias depois da compra", { exact: true })).toHaveCount(0);
    const rodape = celular ? folhaNova : outra;
    await expect(rodape.getByRole("button", { name: "Salvar jornada" })).toBeDisabled();
    await rodape.getByRole("button", { name: "Cancelar" }).click();
    await expect(page.getByRole("form", { name: "Nova jornada" })).toHaveCount(0);
  } finally {
    await page.close();
  }
});
