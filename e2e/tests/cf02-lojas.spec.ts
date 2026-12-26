// toque:ok o spec escolhe as próprias janelas (setViewportSize em 390, 820, 1180...) dentro do teste; rodar nos perfis de toque repetiria a mesma varredura 5 vezes
import { expect, test } from '@playwright/test';
import { semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
test.use({ hasTouch: true });
test('CF02: gerenciar lojas', async ({ page }, info) => {
 await cadastrarEmpresa(page, 'CF02 E2E', emailUnico("cf02", info), { nome: 'Administrador', titulo: 'Administrador' });
 await page.goto('/configuracoes/lojas');
 await page.getByRole('button',{name:'Nova loja',exact:true}).click();
 await page.getByLabel('Nome', {exact:true}).fill('Filial CF02');
 await page.getByRole('button',{name:'Criar loja',exact:true}).click();
 let row=page.getByRole('row').filter({hasText:'Filial CF02'});
 await row.getByRole('button',{name:'Editar',exact:true}).click();
 await page.getByLabel('Nome',{exact:true}).fill('Filial revisada');
 await page.getByRole('button',{name:'Salvar',exact:true}).click();
 row=page.getByRole('row').filter({hasText:'Filial revisada'});
 await row.getByRole('button',{name:'Visualizar',exact:true}).click();
 await expect(page.getByRole('dialog')).toContainText('Filial revisada');
 await page.keyboard.press('Escape');
 await row.getByRole('button',{name:'Inativar',exact:true}).click();
 await page.getByRole('dialog').getByRole('button',{name:'Inativar',exact:true}).click();
 await expect(row).toContainText('Inativa');
 await row.getByRole('button',{name:'Reativar',exact:true}).click();
 await page.getByRole('dialog').getByRole('button',{name:'Reativar',exact:true}).click();
 await expect(row).toContainText('Ativa');
 // a loja da própria sessão: a tela leva para outra loja ativa antes de inativar
 const atual=page.getByRole('row').filter({hasNotText:'Filial'}).filter({hasText:'Ativa'}).first();
 await atual.getByRole('button',{name:'Inativar',exact:true}).click();
 await expect(page.getByRole('dialog')).toContainText('Chaves de API');
 await page.getByRole('dialog').getByRole('button',{name:'Trocar e inativar',exact:true}).click();
 await expect(atual).toContainText('Inativa');
 await page.getByRole('button',{name:'Gerenciar colunas'}).click();
 await page.getByLabel('CEP',{exact:true}).check();
 await page.keyboard.press('Escape');
 await expect(page.getByRole('columnheader',{name:'CEP',exact:true})).toBeVisible();
 for (const width of [1366, 820, 390]) {
   await page.setViewportSize({ width, height: 1000 });
   await semRolagemLateral(page, { referencia: "janela", repetir: true });
   await expect(page.getByRole('button', { name: 'Gerenciar colunas' })).toBeVisible();
   // janela estreita (< 768 px) usa o layout de celular: a loja vira cartão (.lista-cartao) em vez de linha da tabela
   await expect(page.locator('tr, .lista-cartoes article').filter({ hasText: 'Filial revisada' }).getByRole('button', { name: 'Editar', exact: true })).toBeVisible();
   await page.screenshot({ path: `test-results/cf02-lojas-${width}.png`, fullPage: true });
 }
 await page.getByLabel('Buscar lojas').fill('inexistente');
 await expect(page.getByText('Registros: 0 no total')).toBeVisible();
});
