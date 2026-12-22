// «Hoje» do Modo vendedor (AG-11): as leituras e a conclusão sem sinal. Tudo em cima do que o campo já tem: a rota baixada (`useRotaCampo`),
// o cache de leituras (`comCache`, como as formas de pagamento) e a fila (`filaCampo`, como o check-in). Nenhuma tabela, rota ou fila nova.
//  - leitura: online pergunta ao servidor e guarda; sem sinal devolve a última guardada;
//  - concluir tarefa ou retorno: entra na fila (`tipo: "agenda"`, o `enviarHttp` de sempre) e sobe sozinho; a tela já o tira da lista.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef } from "react";
import { hojeISO } from "../../lib/datas";
import { api } from "../../lib/session";
import type { Escopo } from "../../lib/offline/armazem";
import { filaCampo } from "../../lib/offline/fila";
import { comCache } from "../../lib/offline/leituras";
import { ehErroDeRede } from "../../lib/offline/rede";
import { novoId } from "../../lib/id";
import { estadoDaLista } from "../../ui/ErroCarregar";
import { buscarOportunidades } from "./crm-oport";
import { useFila } from "./fila-campo";
import { caminhoConclusao, conclusoesDaFila, TIPO_FILA_CONCLUSAO, type CorpoConclusaoFila, type ItemAgenda, type OportCampo } from "./hoje-regras";

const chave = (e: Escopo | undefined) => (e ? `${e.user_id}:${e.loja_id}` : "");
/** Nada guardado no aparelho: sem sinal é «ainda não baixado»; com sinal, o servidor falhou e a tela mostra o erro com «Tentar de novo». */
const falhaDe = (estado: ReturnType<typeof estadoDaLista>, erro: unknown) => (estado === "erro" ? (ehErroDeRede(erro) ? ("sem-sinal" as const) : ("erro" as const)) : null);

/** Tarefas e retornos próprios em aberto até hoje (os atrasados vêm junto): a mesma leitura de Agenda › Tarefas e Retornos. */
export function useAgendaCampo(e: Escopo | undefined, ligado: boolean) {
  const hoje = hojeISO();
  const q = useQuery({
    queryKey: ["campo", "hoje", "agenda", chave(e), hoje],
    enabled: !!e && ligado,
    retry: false,
    staleTime: 30_000,
    queryFn: () =>
      comCache<ItemAgenda[]>(e!, "agenda-hoje", async () => (await api.call(api.client.GET("/agenda", { params: { query: { de: hoje, ate: hoje, abertos: true, tipos: "tarefa,retorno", camadas: "meus" } } }))).itens),
  });
  return { ...q, itens: q.data ?? [], falha: falhaDe(estadoDaLista(q, false), q.error) };
}

/** Oportunidades abertas do próprio vendedor (a próxima ação vencida vira «retorno»). Guarda só as abertas, que é o que o «Hoje» usa. */
export function useOportunidadesCampo(e: Escopo | undefined, vendedorId: string | undefined, ligado: boolean) {
  const q = useQuery({
    queryKey: ["campo", "hoje", "oport", chave(e), vendedorId ?? ""],
    enabled: !!e && ligado,
    retry: false,
    staleTime: 30_000,
    queryFn: () => comCache<OportCampo[]>(e!, "oport-hoje", async () => (await buscarOportunidades(vendedorId)).items.filter((o) => o.etapa_tipo === "aberta")),
  });
  return { ...q, itens: q.data ?? [], falha: falhaDe(estadoDaLista(q, false), q.error) };
}

/** Tarefa ou retorno feito: vai para a fila e sobe quando houver sinal (a concluída é idempotente no servidor). */
export async function enfileirarConclusao(e: Escopo, c: CorpoConclusaoFila): Promise<void> {
  await filaCampo(e).enfileirar({ tipo: TIPO_FILA_CONCLUSAO, metodo: "POST", caminho: caminhoConclusao(c.id), corpo: c.ocorrencia ? { ocorrencia: c.ocorrencia } : {}, idempotency_key: novoId() });
  try {
    void navigator.storage?.persist?.();
  } catch {
    // melhor-esforço: sem a API só não pede
  }
}

/**
 * As conclusões que esperam na fila e a releitura quando uma sobe: a lista deixa de esconder o item porque o servidor já o tem como concluído.
 */
export function useConclusoesNaFila(e: Escopo | undefined): CorpoConclusaoFila[] {
  const fila = useFila(e);
  const qc = useQueryClient();
  const feitas = useMemo(() => conclusoesDaFila(fila), [fila]);
  const antes = useRef(feitas.length);
  useEffect(() => {
    if (feitas.length < antes.current) void qc.invalidateQueries({ queryKey: ["campo", "hoje"] });
    antes.current = feitas.length;
  }, [feitas.length, qc]);
  return feitas;
}
