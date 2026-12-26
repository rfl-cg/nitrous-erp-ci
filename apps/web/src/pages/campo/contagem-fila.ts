// Contagem de estoque sem sinal (LX-08), em cima da fila do LX-00a (`lib/offline/fila`).
// Cada bip com a quantidade vira um item «contagem» na fila: POST /contagens/{id}/leituras com a `chave` igual à Idempotency-Key do item,
// então repetir o envio (resposta perdida, sinal que volta no meio) nunca duplica. A hora do bip fica no corpo (`lida_em`); o `enviado_em`
// é posto na hora de mandar, para o servidor corrigir o relógio errado do aparelho. A contagem é cega: nada aqui guarda saldo do sistema.
import type { Escopo } from "../../lib/offline/armazem";
import { enviarHttp, filaCampo, type ItemFila } from "../../lib/offline/fila";
import { novoId } from "../../lib/id";
import { corpoDeEnvio, type CorpoLeitura } from "./contagem-regras";
import { gravar, ler } from "../../lib/armazenamento";

// TEST-94: o corpo da leitura e as contas puras moram em `contagem-regras.ts` (carrega no Node); daqui saem as mesmas exportações de sempre.
export { corpoDeEnvio, doContagem, ehContagem, type CorpoLeitura } from "./contagem-regras";

export async function enviarContagem(item: ItemFila) {
  const c = item.corpo as CorpoLeitura;
  return enviarHttp({ ...item, caminho: `/contagens/${c.contagem_id}/leituras`, corpo: corpoDeEnvio(c) });
}

/** Guarda a leitura na fila (e tenta subir já, se houver sinal: o motor escuta `aoEnfileirar`). */
export async function enfileirarLeitura(e: Escopo, l: Omit<CorpoLeitura, "chave">): Promise<ItemFila> {
  const chave = novoId();
  const corpo: CorpoLeitura = { ...l, chave };
  return filaCampo(e).enfileirar({ tipo: "contagem", metodo: "POST", caminho: `/contagens/${l.contagem_id}/leituras`, corpo, idempotency_key: chave });
}

// A contagem escolhida neste aparelho, por loja (só uma conveniência: sem armazenamento, escolhe a primeira).
const chaveEscolha = (e: Escopo) => `nitrous:contagem-atual:${e.user_id}:${e.loja_id}`;
export const lerEscolha = (e: Escopo) => ler("local", chaveEscolha(e)) ?? "";
export const gravarEscolha = (e: Escopo, id: string) => {
  gravar("local", chaveEscolha(e), id); // sem armazenamento: vale só por esta abertura
};
