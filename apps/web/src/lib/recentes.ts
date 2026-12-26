// Últimos clientes e produtos escolhidos nos campos de busca (sugestoes-63): ficam no aparelho, separados por pessoa e loja
// (a loja já é de uma empresa só), guardam só ids e nome e são apagados ao sair. Quem escolhe um deles consulta o cadastro de
// novo, então permissão, situação e preço são os de hoje.
import { apagarPorPrefixo, gravarJson, lerJson } from "./armazenamento.ts";

/** `foto`: só em produto, o id da foto (`null` mostra o quadro padrão). */
export type Recente = { id: string; nome: string; foto?: string | null };

export const PREFIXO_RECENTES = "nitrous:recentes:";
export const MAX_ESCOLHIDOS = 5;

export const chaveRecentes = (tipo: string, usuario: string, loja: string) => `${PREFIXO_RECENTES}${tipo}:${usuario}:${loja}`;

const valido = (r: unknown): r is Recente => !!r && typeof (r as Recente).id === "string" && typeof (r as Recente).nome === "string";

export const lerEscolhidos = (chave: string): Recente[] => lerJson<Recente[]>("local", chave, [], Array.isArray).filter(valido).slice(0, MAX_ESCOLHIDOS);

/** O escolhido vai para o começo, sem repetir. Só id e nome são guardados. */
export function lembrarEscolhido(chave: string, { id, nome, foto }: Recente) {
  gravarJson("local", chave, [{ id, nome, ...(foto === undefined ? {} : { foto }) }, ...lerEscolhidos(chave).filter((r) => r.id !== id)].slice(0, MAX_ESCOLHIDOS));
}

export function esquecerEscolhido(chave: string, id: string) {
  gravarJson("local", chave, lerEscolhidos(chave).filter((r) => r.id !== id));
}

/** Ao sair da conta: nenhum nome fica para o próximo que usar o aparelho. */
export const apagarEscolhidos = () => apagarPorPrefixo("local", PREFIXO_RECENTES);

/** Os campos de busca de cliente guardam os últimos escolhidos no mesmo lugar. */
export const RECENTES_CLIENTE = { tipo: "cliente", titulo: "Clientes escolhidos recentemente", de: (p: { id: string; nome: string }): Recente => ({ id: p.id, nome: p.nome }) };
