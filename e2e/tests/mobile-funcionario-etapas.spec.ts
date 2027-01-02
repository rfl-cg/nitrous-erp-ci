import { confirmarNoCelular } from "./helpers/acesso";
import { expect, test } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { verificaLayoutAssistente, aplicarTema } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("funcionario: etapas, lojas, acesso e formulario completo", async ({ browser }, info) => {
 test.setTimeout(TEMPO.fluxo);
 const ctx = await contextoDoPerfil(browser, info);
 const p = await ctx.newPage();
 await cadastrarEmpresa(p, `Equipe ${Date.now()}`, `e03.${info.project.name}.${Date.now()}@nitrous.test`);
 const next = p.getByTestId("assistente-proximo");
 const passo = passoDoAssistente(p);
 await p.goto("/cadastros/funcionarios/novo");
 await p.getByTestId("func-nome").fill("Equipe sem acesso");
 for (const tema of ["light", "dark"]) {
   await aplicarTema(p, tema);
   for (const width of perfil(info).larguras) {
     await p.setViewportSize({width,height:info.project.use.viewport?.height ?? 900});
     await verificaLayoutAssistente(p, !!info.project.use.hasTouch);
   }
 }

 await verificaLayoutAssistente(p, !!info.project.use.hasTouch);
 await next.click();
 await expect(passo).toContainText("Acesso");
 // no passo a passo os títulos das seções ficam ocultos (E-03); a seção de IP aparece pelo botão
 await expect(p.getByRole("button", {name:"Adicionar IP"})).toBeVisible();
 await next.click();
 await expect(passo).toContainText("Lojas");
 await p.locator(".loja-card input").uncheck();
 await next.click();
 await expect(p.getByRole("alert")).toContainText("Selecione pelo menos uma loja.");
 await p.locator(".loja-card input").check();
 for (let i=0;i<3;i++) { await verificaLayoutAssistente(p, !!info.project.use.hasTouch); await next.click(); }
 await expect(p.getByTestId("revisao")).toContainText("Equipe sem acesso");
 await p.getByTestId("salvar").click();
 await expect(p.getByRole("heading", {level:1})).toContainText("Equipe sem acesso");
 await p.goto("/cadastros/funcionarios/novo");
 await p.getByTestId("func-nome").fill("Equipe com acesso");
 await next.click();
 await p.getByRole("switch").click();
 await p.getByTestId("func-email").fill(emailUnico("usuario", info));
 await p.getByTestId("func-senha").fill("curta");
 await next.click();
 await expect(passo).toContainText("Grupo de acesso");
 await verificaLayoutAssistente(p, !!info.project.use.hasTouch);
 await p.getByTestId("func-grupo").selectOption({index:1});
 for(let i=0;i<4;i++) await next.click();
 await p.getByTestId("salvar").click();
 await confirmarNoCelular(p, "Alterar acesso");
 await expect(passo).toContainText("Acesso");
 await expect(p.getByTestId("func-senha")).toHaveValue("curta");
 await p.getByRole("button",{name:"Ver formul\u00e1rio completo",exact:true}).click();
 await expect(p).toHaveURL(/completo=1/);
 await expect(p.getByTestId("func-nome")).toHaveValue("Equipe com acesso");
 await expect(p.getByTestId("func-senha")).toHaveValue("curta");
 await p.getByTestId("func-senha").fill(SENHA);
 await p.getByTestId("salvar").click();
 await confirmarNoCelular(p, "Alterar acesso");
 await expect(p.getByRole("heading",{level:1})).toContainText("Equipe com acesso");
 await ctx.close();
});
