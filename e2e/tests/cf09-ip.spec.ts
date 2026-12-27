// toque:ok abre contextos próprios por largura (390, 820, 1180...) com hasTouch/isMobile escolhidos no spec; o perfil do projeto não entra
import { test, expect } from "@playwright/test";
import { emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { aplicarTema } from "./helpers/layout";
for (const largura of [1920,1366,1180,820,390]) test(`limita acesso por IP em ${largura}px`, async ({ browser }, info) => {
 const page=await browser.newPage({viewport:{width:largura,height:1000},hasTouch:largura<=1180,isMobile:largura===390});
 try {
 await cadastrarEmpresa(page, "IP E2E", emailUnico("cf09", info), { nome: "Admin IP", senha: "senha-forte-123" });
 await expect(page.getByTestId("loja-atual")).toContainText("IP E2E", {timeout:30000});
 await page.goto("/cadastros/funcionarios/novo?completo=1");
 await page.getByTestId("func-nome").fill("Restrito IP");
 await page.getByRole("button",{name:"Adicionar IP"}).click();
 await page.getByLabel("IP permitido 1").fill("192.0.2.0/24");
 await page.getByRole("button",{name:"Adicionar IP"}).click();
 await page.getByLabel("IP permitido 2").fill("2001:db8::/32");
 for (const tema of ["light","dark"]) {
 await aplicarTema(page, tema);
 await page.getByRole("heading",{name:"Limite os acessos por IP"}).scrollIntoViewIfNeeded();
 await page.screenshot({path:`test-results/cf09-${largura}-${tema}.png`,fullPage:true});
 expect(await page.locator(".form-body").evaluate(el=>el.getBoundingClientRect().right <= innerWidth)).toBeTruthy();
 }
 await page.getByTestId("salvar").click();
 await expect(page.getByText("Funcionário cadastrado")).toBeVisible();
 // dentro do <main>: a região «anuncio-rota» (A11Y-09, fora do main) repete o título da tela
 await page.locator("main").getByText("Restrito IP",{exact:true}).click();
 await expect(page.getByLabel("IP permitido 1")).toHaveValue("192.0.2.0/24");
 await expect(page.getByLabel("IP permitido 2")).toHaveValue("2001:db8::/32");
 // editar e salvar um funcionário existente (o GET volta no PUT) não pode dar erro de validação
 await page.getByTestId("func-nome").fill("Restrito IP Editado");
 await page.getByTestId("salvar").click();
 await expect(page.getByText("Funcionário atualizado")).toBeVisible();
 await page.locator("main").getByText("Restrito IP Editado",{exact:true}).click();
 await expect(page.getByLabel("IP permitido 1")).toHaveValue("192.0.2.0/24");
 } finally { await page.close(); }
});
