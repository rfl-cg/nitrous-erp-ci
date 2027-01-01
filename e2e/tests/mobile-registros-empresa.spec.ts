import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";

// REG-05: a central de registros da empresa. Um preço alterado pela API é achado na tela, com o antes e o depois; os filtros
// sobrevivem a recarregar; quem não tem a permissão do detalhe ou do cadastro não recebe o valor.

const BUSCA = "Código da operação ou nome da ação";

async function buscar(page: Page, texto: string) {
  await page.getByLabel(BUSCA, { exact: true }).fill(texto);
  await expect(page).toHaveURL(/[?&]q=/);
}

test("central de registros: acha a alteração de preço, mostra antes e depois e mantém os filtros", async ({ page, request }, info) => {
  const { email, post, put, get } = await empresaPorApi(request, { prefixo: "registros", empresa: "Registros E2E", nome: "Operador Registros", base }, info);
  const lojas = [{ loja_id: (await get("/lojas"))[0].id as string }];
  const servico = await post("/servicos", { nome: "Corte Registro", valor_venda: "10.00", lojas });
  await put(`/servicos/${servico.id}`, { nome: "Corte Registro", valor_venda: "12.50", lojas });

  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto("/configuracoes/registros");
  await buscar(page, "servico.atualizado");
  const linhas = page.getByTestId("registro-linha");
  await expect(linhas).toHaveCount(1);
  await expect(linhas.first()).toContainText("Operador Registros");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });

  await linhas.first().click();
  const detalhe = page.getByTestId("registro-detalhe");
  const preco = detalhe.getByTestId("registro-campo").filter({ hasText: "Preço de venda" });
  await expect(preco).toContainText("R$ 10,00");
  await expect(preco).toContainText("R$ 12,50");
  await expect(detalhe).not.toContainText("valor_venda");
  // «sem erro» não é «concluído»: o registro aguardando ou sem resposta chega do mesmo jeito
  await expect(detalhe).not.toContainText("Concluído");
  await semRolagemLateral(page);

  // recarregar mantém a busca e o registro aberto
  await page.reload();
  await expect(preco).toContainText("R$ 12,50");
  await page.getByRole("button", { name: perfil(info).celular ? "Voltar" : "Fechar", exact: true }).click();
  await expect(detalhe).toHaveCount(0);
  await expect(page.getByLabel(BUSCA, { exact: true })).toHaveValue("servico.atualizado");
  await expect(linhas).toHaveCount(1);

  // nada encontrado: a tela diz e devolve os filtros ao padrão
  await page.getByLabel(BUSCA, { exact: true }).fill("codigo.inexistente");
  await expect(page.getByText("Nenhum registro no período")).toBeVisible();
  await page.getByRole("button", { name: "Limpar filtros" }).click();
  await expect(page.getByLabel(BUSCA, { exact: true })).toHaveValue("");
  await expect(linhas.first()).toBeVisible();
  await semRolagemLateral(page);
});

test("central de registros: sem a permissão do detalhe ou do cadastro o valor não aparece", async ({ page, request }, info) => {
  const { post, put, get } = await empresaPorApi(request, { prefixo: "registros-r", empresa: "Registros Restritos E2E", nome: "Dono Registros", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const lojas = [{ loja_id: loja }];
  const servico = await post("/servicos", { nome: "Corte Restrito", valor_venda: "10.00", lojas });
  await put(`/servicos/${servico.id}`, { nome: "Corte Restrito", valor_venda: "98.76", lojas });
  const pessoa = async (nome: string, permissoes: string[]) => {
    const grupo = await post("/grupos-acesso", { nome, permissoes });
    const email = emailUnico("registros-u", info);
    await post("/funcionarios", { nome, email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
    return email;
  };
  const soSeguranca = await pessoa("Auditora Sem Detalhe", ["config.seguranca"]);
  const semCadastro = await pessoa("Consulta Sem Cadastro", ["config.registros.ver"]);

  for (const [email, titulo, frase] of [
    [soSeguranca, "Auditora", "Os valores de antes e depois exigem a permissão «Consultar a central de registros da empresa»."],
    [semCadastro, "Consulta", "Detalhe não disponível para este registro."],
  ]) {
    await entrar(page, email, { exato: true, titulo });
    await page.goto("/configuracoes/registros");
    await buscar(page, "servico.atualizado");
    // uma linha só: a lista já é a da busca, não a anterior
    await expect(page.getByTestId("registro-linha")).toHaveCount(1);
    await page.getByTestId("registro-linha").click();
    const detalhe = page.getByTestId("registro-detalhe");
    await expect(detalhe).toContainText(frase);
    await expect(detalhe).not.toContainText("98,76");
    await semRolagemLateral(page);
  }
});
