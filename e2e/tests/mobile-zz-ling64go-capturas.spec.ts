import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";

// Temporário (LING-64 parte B): fotografa as mensagens mais longas do servidor em 360 px. Não entra no branch.
const CAMPO = "A venda pede o local de entrega na NF-e, que usa o CPF ou CNPJ do cliente, mas o cadastro do cliente não tem um documento válido. Corrija o cadastro ou desative «Informar o local de entrega na NF-e».";
const AVISO = "A loja é optante pelo Simples Nacional e está dispensada da EFD ICMS/IPI: o ICMS é recolhido no DAS. Se a UF ou o fisco exigir o arquivo, ative «EFD obrigatória» em Fiscal › Impostos e certificado › Configurações.";

async function foto(page: Page, info: TestInfo, nome: string) {
  await info.attach(nome, { body: await page.screenshot({ animations: "disabled" }), contentType: "image/png" });
  await semRolagemLateral(page, { mensagem: `rolagem lateral em ${nome}` });
  console.log(`CAPTURA ${nome}: sem rolagem lateral`);
}

test("capturas das mensagens longas", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "ling64", empresa: "Ling Capturas", nome: "Dona Ling" }, info);
  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  let n = 0;
  await page.route(/\/v1\/clientes$/, (r) => {
    if (r.request().method() !== "POST") return r.continue();
    return r.fulfill(n++ === 0
      ? respostaProblema(422, "Unprocessable Entity", { detail: "Falha de validação", errors: [{ location: "body.nome", message: CAMPO }] })
      : respostaProblema(409, "Conflict", { detail: AVISO }));
  });
  for (const nome of ["campo", "aviso"]) {
    await page.goto("/cadastros/clientes/novo?completo=1");
    await page.getByTestId("nome").fill("Cliente de Teste");
    await page.getByTestId("salvar").click();
    await expect(page.getByText(nome === "campo" ? CAMPO : AVISO).first()).toBeVisible();
    if (nome === "campo") await page.getByText(CAMPO).first().evaluate((el) => el.scrollIntoView({ block: "center" }));
    await foto(page, info, nome);
  }
  expect(false, "falha proposital: publica o relatório com as capturas").toBe(true);
});
