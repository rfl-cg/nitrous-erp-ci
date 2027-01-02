import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test, type APIRequestContext, type TestInfo } from "@playwright/test";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { verificaLayout } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// ROB-09: tela que abre preenchida por parâmetro de endereço (Ajuste de estoque via Integridade; Publicar anúncio via «anunciar») não
// engole a falha da leitura do item: a leitura volta 500, o aviso aparece e a tela continua utilizável, sem tentar de novo sozinha.
// Computador e perfis de toque (o teste olha o toque e a largura, não o nome do perfil).

const ml = process.env.E2E_ML_URL ?? "";
if (ml) usaFakesDosCanais(); // os falsos dos canais têm estado único: um spec de canais por vez
const AVISO = "Não foi possível carregar o item do link. Selecione o item na lista.";

async function preparo(request: APIRequestContext, info: Pick<TestInfo, "project">) {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "link.falha", empresa: "Link Falha E2E", nome: "Dono Link", base: api }, info);
  const lojas = await get("/lojas");
  const produto = (await post("/produtos", { nome: "Item Link E2E", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "5" }] })) as { id: string };
  return { email, produto };
}

test("ajuste de estoque pelo link: leitura do item falha, avisa e a tela segue", async ({ page, request, hasTouch }, info) => {
  const { email, produto } = await preparo(request, info);
  await entrar(page, email, { exato: true, titulo: "Dono" });
  let leituras = 0;
  await page.route(`**/v1/produtos/${produto.id}/para-operacao-estoque*`, (route) => {
    leituras++;
    return route.fulfill(respostaProblema(500, "Erro interno", { type: null, detail: null }));
  });
  await page.goto(`/estoque/ajustes/novo?item=${produto.id}&qtd=2`);
  await expect(page.getByText(AVISO)).toBeVisible();
  // a tela continua utilizável: o formulário está aí, sem a linha do item, e a pessoa escolhe pela busca
  await expect(page.getByTestId("salvar-ajuste")).toBeVisible();
  await expect(page.getByLabel("Observações")).toBeEditable();
  await expect(page.getByText("Item Link E2E")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  // sem nova tentativa sozinha
  const antes = leituras;
  await expect.poll(() => leituras).toBe(antes);
  expect(leituras).toBeLessThanOrEqual(2);
});

test("publicar anúncio pelo link: leitura do produto falha, avisa e a gaveta segue", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  test.skip(!ml, "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh");
  const { email, produto } = await preparo(request, info);
  const vendedor = `7${String(Date.now()).slice(-8)}`;
  await request.post(`${ml}/__fake/reset`);
  await request.post(`${ml}/__fake/vendedor`, { data: { id: vendedor, tipo: "PJ" } });
  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/canais");
  await page.getByTestId("conectar-conta").click();
  await page.getByRole("dialog", { name: "Conectar uma conta de canal" }).getByTestId("conectar-continuar").click();
  await expect(page.getByTestId("conta-canal")).toHaveCount(1, { timeout: 30_000 });

  await page.route(`**/v1/produtos/${produto.id}*`, (route) => route.fulfill(respostaProblema(500, "Erro interno", { type: null, detail: null })));
  await page.goto(`/canais/anuncios?publicar=${produto.id}`);
  await expect(page.getByText(AVISO)).toBeVisible();
  const gaveta = page.getByTestId("publicar-anuncio");
  await expect(gaveta).toBeVisible();
  await expect(gaveta.getByTestId("pub-titulo")).toHaveCount(0); // sem item, a gaveta fica no passo de escolher o produto
  if (hasTouch) await verificaLayout(page, { formularios: true });
});
