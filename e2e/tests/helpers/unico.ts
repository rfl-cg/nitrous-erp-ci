import { randomUUID } from "node:crypto";
import type { TestInfo } from "@playwright/test";

/**
 * E-mail único para a empresa ou o usuário do teste: `<prefixo>.<perfil>.<relógio>.<8 aleatórios>@nitrous.test` (minúsculo, regra 10).
 * Os specs de toque rodam nos 6 perfis em paralelo e o e-mail é a chave do cadastro: só o relógio repete no mesmo milissegundo.
 * `info` põe o nome do perfil no e-mail, só para achar o dono dele no Mailpit; nenhuma asserção deve depender dele.
 * Guarde o valor numa constante e use a constante nas asserções.
 */
export function emailUnico(prefixo: string, info?: Pick<TestInfo, "project">): string {
  const perfil = info?.project.name.replace(/\s+/g, "");
  const partes = [prefixo, perfil, Date.now().toString(36), randomUUID().replace(/-/g, "").slice(0, 8)];
  return `${partes.filter(Boolean).join(".")}@nitrous.test`.toLowerCase();
}

/**
 * Vários e-mails estáveis para o mesmo describe (admin, vendedor, gerente…): `emails("admin")` gera o valor na primeira chamada
 * (com `emailUnico`) e devolve o mesmo nas seguintes, para o login, a API e as asserções verem o mesmo endereço.
 * Crie uma vez por describe (ou por teste), nunca no topo do módulo compartilhado entre testes que precisam de empresas diferentes.
 */
export function emailsUnicos(prefixo: string, info?: Pick<TestInfo, "project">): (papel: string) => string {
  const guardados = new Map<string, string>();
  return (papel) => {
    let e = guardados.get(papel);
    if (!e) guardados.set(papel, (e = emailUnico(`${prefixo}.${papel}`, info)));
    return e;
  };
}
