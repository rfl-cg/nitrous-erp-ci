import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// Temporário (CNPJ-62): só tira as imagens de antes e depois. Reprova no fim de propósito para o espelho guardar o relatório.
const receita = {
  cnpj: "50200200000166", razao_social: "FILIAL NORTE DE TESTE LTDA", nome_fantasia: "LOJA NORTE", situacao: "ATIVA", cnae: "4761003", email: "contato@nitrous.test", telefone: "7133334444",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" },
};

test("imagens do passo Lojas e de Nova loja", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await page.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ json: receita }));
  await cadastrarEmpresa(page, "Previa CNPJ", emailUnico("previa62", info));
  for (const [largura, altura] of [info.project.use.isMobile ? [390, 844] : [1366, 900]]) {
    await page.setViewportSize({ width: largura, height: altura });
    for (const tema of ["light", "dark"]) {
      for (const tela of ["onboarding", "lojas"]) {
        if (tela === "onboarding") {
          await page.goto("/configurar?passo=lojas");
          await page.getByTestId("cfg-add-loja").click();
          await page.getByTestId("cfg-nova-cnpj").fill(receita.cnpj);
        } else {
          await page.goto("/configuracoes/lojas");
          await page.getByRole("button", { name: "Nova loja", exact: true }).click();
          await page.getByRole("dialog").getByLabel("CNPJ", { exact: true }).fill(receita.cnpj);
        }
        await aplicarTema(page, tema);
        await expect(tela === "onboarding" ? page.getByTestId("cfg-nova-cnpj") : page.getByRole("dialog").getByLabel("CNPJ", { exact: true })).toHaveValue(/50\.200/);
        await info.attach(`${tela}-${largura}-${tema}`, { body: await page.screenshot({ animations: "disabled" }), contentType: "image/png" });
      }
    }
  }
  expect("imagens tiradas", "reprova de propósito para guardar o relatório").toBe("");
});
