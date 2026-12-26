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

/** O cadastro de hoje de um escolhido, ou `null` quando ele não existe mais ou foi anonimizado. */
export type ConferirEscolhido = (r: Recente, sinal: AbortSignal) => Promise<Recente | null>;

/**
 * Confirma cada escolhido antes de mostrar (o nome guardado nunca vai para a tela): volta só quem responde, com os dados de hoje.
 * Quem não existe mais (ou a pessoa não pode mais ver) sai do aparelho; sem conexão ou com o servidor fora, não aparece e nada é apagado.
 * `ignorar`: o próprio cadastro em edição, que não se oferece nem se apaga.
 */
export async function conferirEscolhidos(chave: string, conferir: ConferirEscolhido, sinal: AbortSignal, ignorar?: string): Promise<Recente[]> {
  const respostas = await Promise.all(
    lerEscolhidos(chave)
      .filter((r) => r.id !== ignorar)
      .map(async (r) => {
        let atual: Recente | null = null;
        try {
          atual = await conferir(r, sinal);
        } catch (e) {
          if (!ehStatus(e, 403, 404)) return null;
        }
        if (!atual && !sinal.aborted) esquecerEscolhido(chave, r.id);
        return atual;
      }),
  );
  return respostas.filter((r): r is Recente => !!r);
}

/** Ao sair da conta: nenhum nome fica para o próximo que usar o aparelho. */
export const apagarEscolhidos = () => apagarPorPrefixo("local", PREFIXO_RECENTES);
