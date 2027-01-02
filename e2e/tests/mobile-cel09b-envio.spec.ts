import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { deitarCelular } from "./helpers/navegacao";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-09B: envio em duplicidade. Girar o aparelho com o envio em andamento não manda o pedido de novo, e a resposta perdida seguida
// de nova tentativa usa a mesma Idempotency-Key: o servidor não aplica o reajuste outra vez.

/** Guarda a chave de cada POST da rota e os segura até `soltar`. */
async function segurarEnvios(page: Page, rota: string) {
  let soltar!: () => void;
  const presos = new Promise<void>((resolver) => (soltar = resolver));
  const chaves: string[] = [];
  await page.route(rota, async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    chaves.push(route.request().headers()["idempotency-key"] ?? "");
    await presos;
    await route.continue();
  });
  return { chaves, soltar };
}

test("girar o aparelho com o envio em andamento não envia a promoção nem o cupom de novo", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "só o celular troca de vista ao girar");
  test.setTimeout(TEMPO.fluxo);
  const { email, get } = await empresaPorApi(request, { prefixo: "cel09b-giro", empresa: "Envio Único E2E", nome: "Dono Envio", base }, info);
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/itens/promocoes");

  const casos = [
    {
      rota: "**/v1/promocoes",
      botao: "Salvar promoção",
      aviso: "Promoção salva",
      async preencher() {
        await page.getByTestId("nova-promocao").click();
        await page.getByLabel("Nome", { exact: true }).fill("Semana do giro");
        await page.getByLabel("Vale para").selectOption("pedido");
        await page.getByLabel("Desconto (%)").fill("10");
        return page.getByLabel("Nome", { exact: true });
      },
    },
    {
      rota: "**/v1/cupons",
      botao: "Salvar cupom",
      aviso: "Cupom salvo",
      async preencher() {
        await page.getByRole("tab", { name: "Cupons" }).click();
        await page.getByTestId("novo-cupom").click();
        const codigo = page.getByRole("dialog").getByLabel(/^Código/); // o rótulo leva a dica do campo
        await codigo.fill("GIRO10");
        await page.getByLabel("Desconto (%)").fill("10");
        return codigo;
      },
    },
  ];

  for (const caso of casos) {
    const campo = await caso.preencher();
    const envio = await segurarEnvios(page, caso.rota);
    const salvar = page.getByRole("button", { name: caso.botao });
    await salvar.click();
    await expect.poll(() => envio.chaves.length).toBe(1);

    const emPe = await deitarCelular(page);
    // a janela da outra vista abre com o mesmo formulário e o botão continua travado
    await expect(campo).toBeVisible();
    await expect(salvar).toBeDisabled();
    await salvar.dispatchEvent("click"); // deitado, o botão fica abaixo da dobra: o toque vai direto a ele
    envio.soltar();
    await expect(page.getByText(caso.aviso).first()).toBeVisible();
    await expect(campo).toHaveCount(0);
    expect(envio.chaves).toHaveLength(1);
    expect(envio.chaves[0]).not.toBe("");
    await emPe();
  }

  expect((await get("/promocoes")).total).toBe(1);
  expect((await get("/cupons")).total).toBe(1);
});

test("reajuste com a resposta perdida: confirmar de novo não aplica o percentual outra vez", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "cel09b-perdida", empresa: "Resposta Perdida E2E", nome: "Dona Perdida", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const produto = await post("/produtos", { nome: "Arroz 5 kg", unidade_id: unidade, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "0" }], precos: [{ tabela_id: tabela, valor: "20,00" }] });
  const preco = async () => (await get(`/produtos/${produto.id}`)).precos[0].valor as string;

  await entrar(page, email, { exato: true, aguardarSaida: true });
  const chaves: string[] = [];
  await page.route("**/v1/reajustes-preco", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    chaves.push(route.request().headers()["idempotency-key"] ?? "");
    if (chaves.length > 1) return route.fallback();
    await route.fetch(); // o servidor aplica
    await route.abort("failed"); // e a resposta se perde
  });
  await page.goto("/itens/reajuste-precos");
  await page.getByTestId("reajuste-valor").fill("10");
  await page.getByTestId("reajuste-ver-previa").click();
  await expect(page.getByTestId("reajuste-afetados")).toHaveText("1");
  const aplicar = async () => {
    await page.getByTestId("reajuste-aplicar").click();
    await page.getByRole("dialog").getByRole("button", { name: "Aplicar reajuste" }).click();
  };

  await aplicar();
  await expect(page.getByText("Sem conexão com o servidor.").first()).toBeVisible();
  expect(await preco()).toBe("22.00");
  await aplicar();
  await expect(page.getByTestId("reajuste-resultado")).toContainText("1 produto reajustado");
  expect(await preco()).toBe("22.00");
  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
});

test("promoção alterada e salva no celular não deixa entrada sobrando no voltar", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "vista do celular");
  test.setTimeout(TEMPO.fluxo);
  const { email, post } = await empresaPorApi(request, { prefixo: "cel09b-voltar", empresa: "Promoção Voltar E2E", nome: "Dono Voltar", base }, info);
  await post("/promocoes", { nome: "Semana antiga", tipo: "percentual", escopo: "pedido", valor: "10" });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/itens/produtos");
  await page.goto("/itens/promocoes");

  await page.getByRole("button", { name: "Editar Semana antiga" }).click();
  const nome = page.getByLabel("Nome", { exact: true });
  await nome.fill("Semana nova");
  await page.getByRole("button", { name: "Salvar promoção" }).click();
  await expect(page.getByText("Promoção salva").first()).toBeVisible();
  await expect(nome).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Editar Semana nova" })).toBeVisible();
  await semRolagemLateral(page);

  // um «voltar» chega à tela anterior: a alteração salva não deixou entrada no histórico
  await page.goBack();
  await expect(page).toHaveURL(/\/itens\/produtos$/);
});
