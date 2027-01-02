import { expect, test } from "@playwright/test";
import { capturar } from "./helpers/capturas";
import { cadastrar, conferirLayout, criarDono, descartarPreenchido, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// CD-45: proteção na tela Segurança. O banco é comum aos perfis: a somente leitura de emergência nunca é ativada aqui (os testes Go
// cobrem a regra), o bloqueio usa só endereço de documentação e é removido no fim, e as sessões encerradas são de uma empresa do próprio teste.
const run = Date.now().toString(36);

test("segurança: bloquear endereço, encerrar sessões e registrar a validade de uma chave", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  const cliente = `sessoes.${info.project.name}.${run}@nitrous.test`;
  await cadastrar(request, `Sessões ${info.project.name} ${run}`, cliente);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Segurança$/);
  await expect(page.getByRole("heading", { name: "Somente leitura de emergência" })).toBeVisible();

  // a emergência só pede o motivo; cancelar não muda nada
  await page.getByRole("button", { name: "Ativar somente leitura" }).click();
  const emergencia = page.getByRole("dialog", { name: "Ativar somente leitura" });
  // a confirmação diz o que para e o que continua registrando, a mesma lista do cartão
  await expect(emergencia).toContainText("Fica suspenso");
  await expect(emergencia).toContainText("as mensagens recebidas durante a emergência não são respondidas depois");
  await expect(emergencia).toContainText("Continua em funcionamento");
  await expect(emergencia).toContainText("Avisos de pagamento");
  await emergencia.getByRole("button", { name: "Cancelar" }).click();
  await expect(emergencia).toBeHidden();
  await expect(page.getByRole("button", { name: "Ativar somente leitura" })).toBeVisible();

  // endereço interno é recusado no campo, sem perder o que foi digitado
  await page.getByRole("button", { name: "Bloquear endereço" }).click();
  const bloquear = page.getByRole("dialog", { name: "Bloquear endereço" });
  const endereco = bloquear.getByLabel("Endereço IP ou rede");
  await endereco.fill("127.0.0.1");
  await bloquear.getByLabel(/^Motivo/).fill("Teste de recusa do endereço interno");
  await bloquear.getByRole("button", { name: "Bloquear endereço" }).click();
  await expect(endereco).toHaveAttribute("aria-invalid", "true");
  await expect(endereco).toHaveValue("127.0.0.1");

  const ip = `203.0.113.${(parseInt(run, 36) % 250) + 1}`;
  await endereco.fill(ip);
  // antes de confirmar, quem a faixa alcança
  await expect(bloquear.getByRole("status").filter({ hasText: "nesta faixa de endereços" })).toBeVisible();
  await bloquear.getByRole("button", { name: "Bloquear endereço" }).click();
  await expect(bloquear).toBeHidden();
  const linha = page.getByRole("list", { name: "Endereços bloqueados" }).getByRole("listitem").filter({ hasText: `${ip}/32` });
  await expect(linha).toBeVisible();

  await page.getByRole("button", { name: "Registrar chave" }).click();
  const chave = page.getByRole("dialog", { name: "Registrar chave" });
  const nome = `Certificado de teste ${info.project.name} ${run}`;
  await chave.getByLabel("Nome da chave").fill(nome);
  await chave.getByLabel("Onde é usada").fill("Servidor de teste");
  await chave.getByLabel("Vencimento").fill("2099-01-15");
  // fechar com dados digitados pergunta antes
  await chave.getByRole("button", { name: "Cancelar" }).click();
  await descartarPreenchido(chave);
  await expect(chave).toBeHidden();
  await page.getByRole("button", { name: "Registrar chave" }).click();
  await chave.getByLabel("Nome da chave").fill(nome);
  await chave.getByLabel("Vencimento").fill("2099-01-15");
  await chave.getByLabel(/^Motivo/).fill("Registro da validade no teste");
  await chave.getByRole("button", { name: "Salvar" }).click();
  await expect(chave).toBeHidden();
  await expect(page.getByRole("list", { name: "Chaves e validades" }).getByRole("listitem").filter({ hasText: nome })).toContainText("Vencimento 15/01/2099");

  await conferirLayout(page, info, "segurança com proteção");
  await capturar(page, info, "cd45", "seguranca", true);

  await page.getByRole("button", { name: `Excluir: ${nome}` }).click();
  const excluir = page.getByRole("dialog", { name: "Excluir registro" });
  await excluir.getByLabel(/^Motivo/).fill("Limpeza do registro de teste");
  await excluir.getByRole("button", { name: "Excluir registro" }).click();
  await expect(page.getByRole("button", { name: `Excluir: ${nome}` })).toHaveCount(0);

  await linha.getByRole("button", { name: /^Remover bloqueio/ }).click();
  const remover = page.getByRole("dialog", { name: "Remover bloqueio" });
  await remover.getByLabel(/^Motivo/).fill("Limpeza do bloqueio de teste");
  await remover.getByRole("button", { name: "Remover bloqueio" }).click();
  await expect(linha).toHaveCount(0);

  await page.getByRole("button", { name: "Encerrar sessões" }).click();
  const sessoes = page.getByRole("dialog", { name: "Encerrar sessões" });
  await sessoes.getByLabel("E-mail do usuário").fill(cliente);
  await sessoes.getByLabel(/^Motivo/).fill("Encerramento de acesso no teste");
  await sessoes.getByRole("button", { name: "Encerrar sessões" }).click();
  await expect(sessoes).toBeHidden();
  await expect(page.getByText(/sess(ão encerrada|ões encerradas)/)).toBeVisible();
});
