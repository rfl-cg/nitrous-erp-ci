// Últimos clientes e produtos escolhidos nos campos de busca (sugestoes-63): ficam no aparelho, separados por pessoa e loja
// (a loja já é de uma empresa só), guardam só ids e nome e são apagados ao sair. Quem escolhe um deles consulta o cadastro de
// novo, então permissão, situação e preço são os de hoje.
import { apagarPorPrefixo, gravarJson, lerJson } from "./armazenamento.ts";
import { ehStatus } from "./erro.ts";

/** `foto`: só em produto, o id da foto (`null` mostra o quadro padrão). `servico`: o id é de um serviço. */
export type Recente = { id: string; nome: string; foto?: string | null; servico?: boolean };

export const PREFIXO_RECENTES = "nitrous:recentes:";
export const MAX_ESCOLHIDOS = 5;

export const chaveRecentes = (tipo: string, usuario: string, loja: string) => `${PREFIXO_RECENTES}${tipo}:${usuario}:${loja}`;

const valido = (r: unknown): r is Recente => !!r && typeof (r as Recente).id === "string" && typeof (r as Recente).nome === "string";

export const lerEscolhidos = (chave: string): Recente[] => lerJson<Recente[]>("local", chave, [], Array.isArray).filter(valido).slice(0, MAX_ESCOLHIDOS);

/** O escolhido vai para o começo, sem repetir. Só id e nome são guardados. */
export function lembrarEscolhido(chave: string, { id, nome, foto, servico }: Recente) {
  gravarJson("local", chave, [{ id, nome, ...(foto === undefined ? {} : { foto }), ...(servico ? { servico } : {}) }, ...lerEscolhidos(chave).filter((r) => r.id !== id)].slice(0, MAX_ESCOLHIDOS));
}

export function esquecerEscolhido(chave: string, id: string) {
  gravarJson("local", chave, lerEscolhidos(chave).filter((r) => r.id !== id));
}

/**
 * Responde, na ordem recebida, o cadastro de hoje de cada escolhido: `null` só quando é certo que ele não está mais disponível
 * (excluído, anonimizado, fora do alcance da pessoa) e `undefined` quando não deu para saber. Falhar vale «não deu para saber».
 */
export type ConferirEscolhidos = (escolhidos: Recente[], sinal: AbortSignal) => Promise<(Recente | null | undefined)[]>;

/** Para quem só sabe perguntar um de cada vez: só o 404 afirma que o cadastro não existe. */
export const umPorUm = (um: (r: Recente, sinal: AbortSignal) => Promise<Recente | null>): ConferirEscolhidos => (escolhidos, sinal) =>
  Promise.all(escolhidos.map((r) => um(r, sinal).catch((e) => (ehStatus(e, 404) ? null : undefined))));

/**
 * Confirma cada escolhido antes de mostrar (o nome guardado nunca vai para a tela): volta só quem responde, com os dados de hoje.
 * Só sai do aparelho quem com certeza não está mais disponível; com 403, sem conexão ou com o servidor fora, nada é apagado.
 * `ignorar`: o próprio cadastro em edição, que não se oferece nem se apaga.
 */
export async function conferirEscolhidos(chave: string, conferir: ConferirEscolhidos, sinal: AbortSignal, ignorar?: string): Promise<Recente[]> {
  const pedidos = lerEscolhidos(chave).filter((r) => r.id !== ignorar);
  if (!pedidos.length) return [];
  // melhor-esforço: sem confirmação nada aparece e nada é apagado; a busca do campo avisa as próprias falhas
  const respostas: Awaited<ReturnType<ConferirEscolhidos>> = await conferir(pedidos, sinal).catch(() => []);
  if (!sinal.aborted) respostas.forEach((atual, i) => { if (atual === null) esquecerEscolhido(chave, pedidos[i]!.id); });
  return respostas.filter((r): r is Recente => !!r);
}

/** Ao sair da conta: nenhum nome fica para o próximo que usar o aparelho. */
export const apagarEscolhidos = () => apagarPorPrefixo("local", PREFIXO_RECENTES);
