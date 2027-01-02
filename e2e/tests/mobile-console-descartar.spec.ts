import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, descartarPreenchido, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// CON-69B (sobras): fechar com dados digitados ou marcados pergunta antes também no número do WhatsApp, nas notas da empresa e nos botões
// que mudam um formulário sem digitação. Sem nada preenchido, fecha direto.

const pergunta = { name: "Descartar o que foi preenchido?" };

test("a confirmação de identidade do WhatsApp pergunta antes de descartar a senha digitada", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await page.route((u) => u.pathname === "/v1/plataforma/whatsapp", (r) => r.fulfill({ json: { disponivel: true, provedor: "evolution", situacao: "desconectado", conectado: false } }));
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /WhatsApp/);
  await page.getByRole("button", { name: "Conectar número" }).click();
  const m = page.getByRole("dialog");
  await m.getByRole("button", { name: "Cancelar" }).click();
  await expect(m).toHaveCount(0);

  await page.getByRole("button", { name: "Conectar número" }).click();
  await m.getByLabel("Sua senha").fill("senha-do-teste-123");
  await m.getByRole("button", { name: "Cancelar" }).click();
  await expect(m.getByRole("alertdialog", pergunta)).toBeVisible();
  await conferirLayout(page, info, "descartar-whatsapp");
  await m.getByRole("button", { name: "Continuar preenchendo" }).click();
  await expect(m.getByLabel("Sua senha")).toHaveValue("senha-do-teste-123");
  await m.getByRole("button", { name: "Cancelar" }).click();
  await descartarPreenchido(m);
  await expect(m).toHaveCount(0);
});

test("a ficha da empresa pergunta antes de perder a nota não salva", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Empresas$/);
  const prefixo = `Dono ${info.project.name} `;
  await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(prefixo);
  const linha = page.getByRole("row", { name: new RegExp(`Abrir ${prefixo}`) }).first();
  await linha.click();
  const ficha = page.getByRole("dialog", { name: new RegExp(prefixo) });
  const nota = ficha.getByLabel("Nova nota");
  await nota.fill("anotação ainda não salva");
  await ficha.getByRole("button", { name: "Fechar" }).click();
  await expect(ficha.getByRole("alertdialog", pergunta)).toBeVisible();
  await ficha.getByRole("button", { name: "Continuar preenchendo" }).click();
  await expect(nota).toHaveValue("anotação ainda não salva");
  // campo esvaziado: não há o que descartar
  await nota.fill("");
  await ficha.getByRole("button", { name: "Fechar" }).click();
  await expect(ficha).toHaveCount(0);
});

test("trocar só a duração do cupom já conta como preenchimento", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Cupons/);
  await page.getByRole("button", { name: "Criar cupom" }).click();
  const m = page.getByRole("dialog", { name: "Criar cupom" });
  await m.getByRole("group", { name: "Duração do benefício" }).getByRole("button", { pressed: false }).first().click();
  await m.getByRole("button", { name: "Cancelar" }).click();
  await expect(m.getByRole("alertdialog", pergunta)).toBeVisible();
  await descartarPreenchido(m);
  await expect(m).toBeHidden();
});
