import { expect, test, type Page } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";
import { verificaLayout } from "./helpers/layout";

// SAAS-04: cadastro em etapas com plano. A escolha de plano é SIMULADA por `page.route` (nunca é ligada no servidor: os outros
// testes cadastram empresas em paralelo). O cadastro de verdade, com ela desligada, é o último teste.

const catalogo = {
  teste_dias: 14,
  planos: [
    { codigo: "essencial", nome: "Essencial", descricao: "Para começar.", preco_mensal: "99.90", preco_anual: "999.00", max_usuarios: 3, max_lojas: 1, servicos: [], destaque: true },
    { codigo: "pro", nome: "Pro", descricao: "Para crescer.", preco_mensal: "249.00", servicos: ["fiscal"], destaque: false },
  ],
  servicos: [
    { codigo: "fiscal", nome: "Fiscal", descricao: "NF-e, NFC-e e NFS-e.", preco_mensal: "49.01", depende: [] },
    { codigo: "contabilidade_sped", nome: "Contabilidade e SPED", descricao: "Arquivos fiscais.", preco_mensal: "69.00", depende: ["fiscal"] },
    { codigo: "marketing", nome: "Marketing", descricao: "Campanhas.", depende: [] },
  ],
};

async function ligarNaTela(page: Page) {
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, escolha_de_plano: true } }));
  await page.route("**/v1/auth/planos", (r) => r.fulfill({ json: catalogo }));
}

async function preencherAcesso(page: Page) {
  await expect(page.getByRole("heading", { name: "Dados de acesso" })).toBeVisible();
  await page.getByLabel("Seu nome").fill("Admin");
  await page.getByLabel("E-mail").fill("plano@nitrous.test");
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Continuar" }).click();
}

async function ateOPlano(page: Page) {
  await preencherAcesso(page);
  await page.getByLabel("Nome da empresa").fill("Loja do Plano");
  await page.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByRole("heading", { name: "Seleção do plano" })).toBeVisible();
}

test("etapas, plano, serviços com dependência, resumo e o que vai no cadastro", async ({ page }) => {
  await ligarNaTela(page);
  const enviados: { corpo: Record<string, unknown>; chave: string | undefined }[] = [];
  await page.route("**/v1/auth/cadastro**", (r) => {
    enviados.push({ corpo: r.request().postDataJSON() as Record<string, unknown>, chave: r.request().headers()["idempotency-key"] });
    return r.fulfill(respostaProblema(422, "Invalid", { detail: "Teste", errors: [{ location: "body.plano", message: "Este plano não está mais disponível. Selecione outro." }] }));
  });
  await page.goto("/cadastro");
  await ateOPlano(page);

  const resumo = page.getByTestId("resumo-assinatura");
  await expect(page.getByRole("radio", { name: /^Essencial/ })).toBeChecked();
  await expect(page.getByText("Indicado", { exact: true })).toBeVisible();
  await page.getByRole("checkbox", { name: /^Contabilidade e SPED/ }).check();
  const fiscal = page.getByRole("checkbox", { name: /^Fiscal/ });
  await expect(fiscal).toBeChecked();
  await expect(fiscal).toBeDisabled();
  await expect(resumo).toContainText("R$ 217,91 por mês");

  await page.getByRole("radio", { name: "Anual", exact: true }).check();
  await expect(resumo).toContainText("R$ 999,00 por ano + R$ 118,01 por mês");
  await page.getByRole("radio", { name: /^Pro/ }).check();
  await expect(resumo).toContainText("Preço não definido");
  await expect(resumo.getByText("Total", { exact: true })).toHaveCount(0);
  await expect(page.getByRole("checkbox", { name: /^Fiscal/ })).toBeDisabled();
  await page.getByRole("radio", { name: "Mensal", exact: true }).check();
  await expect(resumo).toContainText("R$ 318,00 por mês");
  await verificaLayout(page);

  await page.getByRole("button", { name: "Iniciar teste de 14 dias" }).click();
  await expect.poll(() => enviados.length).toBe(1);
  expect(enviados[0].corpo).toMatchObject({ empresa: "Loja do Plano", nome: "Admin", email: "plano@nitrous.test", plano: "pro", ciclo: "mensal", servicos: ["contabilidade_sped"] });
  expect(enviados[0].corpo).not.toHaveProperty("preco");
  expect(enviados[0].chave?.length).toBeGreaterThanOrEqual(16);
  // o plano saiu do catálogo entre a tela e o envio: a pessoa seleciona novamente, sem troca automática
  await expect(page.getByText("Este plano não está mais disponível. Selecione outro.")).toBeVisible();
  await expect(page.getByRole("radio", { name: /^Pro/ })).not.toBeChecked();
  await expect(page.getByRole("radio", { name: /^Essencial/ })).not.toBeChecked();
});

test("recarregar mantém o que foi digitado, menos a senha, e volta à etapa", async ({ page }) => {
  await ligarNaTela(page);
  await page.goto("/cadastro");
  await ateOPlano(page);
  await page.getByRole("radio", { name: /^Pro/ }).check();
  await page.reload();
  await expect(page.getByText("Informe a senha novamente para continuar o cadastro.")).toBeVisible();
  await expect(page.getByLabel("E-mail")).toHaveValue("plano@nitrous.test");
  await expect(page.getByLabel("Senha")).toHaveValue("");
  expect(await page.evaluate(() => JSON.stringify({ ...sessionStorage }))).not.toContain("senha-forte-123");
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByRole("radio", { name: /^Pro/ })).toBeChecked();
});

test("girar o aparelho e voltar uma etapa não perdem o que foi digitado", async ({ page }) => {
  await ligarNaTela(page);
  await page.goto("/cadastro");
  await ateOPlano(page);
  await page.getByRole("checkbox", { name: /^Marketing/ }).check();
  const antes = page.viewportSize()!;
  await page.setViewportSize({ width: antes.height, height: antes.width });
  await expect(page.getByRole("checkbox", { name: /^Marketing/ })).toBeChecked();
  await page.setViewportSize(antes);
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page.getByLabel("Nome da empresa")).toHaveValue("Loja do Plano");
  await verificaLayout(page);
});

test("cupom do link sai do endereço; benefício e recusa aparecem na etapa do plano", async ({ page }) => {
  await ligarNaTela(page);
  let recusar = false;
  await page.route("**/v1/auth/cupom", (r) =>
    recusar
      ? r.fulfill(respostaProblema(422, "Invalid", { detail: "Teste", errors: [{ location: "body.cupom", message: "Cupom inválido ou indisponível." }] }))
      : r.fulfill({ json: { tipo: "teste_ampliado", descricao: "Teste de 60 dias." } }),
  );
  await page.goto("/cadastro#cupom=PARCEIRO60");
  await expect(page).toHaveURL(/\/cadastro$/);
  await ateOPlano(page);
  await expect(page.getByLabel("Cupom (opcional)")).toHaveValue("PARCEIRO60");
  await page.getByRole("button", { name: "Aplicar cupom" }).click();
  await expect(page.getByText("Teste de 60 dias.")).toBeVisible();
  recusar = true;
  await page.getByRole("radio", { name: /^Pro/ }).check();
  await expect(page.getByText("Teste de 60 dias.")).toHaveCount(0); // o benefício valia para o outro plano
  await page.getByRole("button", { name: "Aplicar cupom" }).click();
  await expect(page.getByText("Cupom inválido ou indisponível.")).toBeVisible();
  await verificaLayout(page);
});

test("planos que não carregam oferecem nova tentativa; sem as opções, vale o formulário de sempre", async ({ page }) => {
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, escolha_de_plano: true } }));
  let falhar = true;
  await page.route("**/v1/auth/planos", (r) => (falhar ? r.fulfill(respostaProblema(500, "Erro", { detail: "Falha" })) : r.fulfill({ json: catalogo })));
  await page.goto("/cadastro");
  await ateOPlano(page);
  await expect(page.getByText("Não foi possível carregar os planos")).toBeVisible();
  await expect(page.getByRole("button", { name: "Iniciar teste" })).toBeDisabled();
  falhar = false;
  await page.getByRole("button", { name: "Tentar novamente" }).click();
  await expect(page.getByRole("radio", { name: /^Essencial/ })).toBeChecked();

  await page.unroute("**/v1/auth/opcoes");
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill(respostaProblema(500, "Erro", { detail: "Falha" })));
  await page.goto("/cadastro");
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeVisible();
});

test("com a escolha desligada, o cadastro é o de sempre", async ({ page }, info) => {
  await page.goto("/cadastro");
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeVisible();
  await expect(page.getByRole("list", { name: "Etapas do cadastro" })).toHaveCount(0);
  await page.getByLabel("Nome da empresa").fill("Loja sem Plano");
  await page.getByLabel("Seu nome").fill("Admin");
  await page.getByLabel("E-mail").fill(`semplano-${info.project.name}-${Date.now()}@nitrous.test`);
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect(page).not.toHaveURL(/\/cadastro/);
});
