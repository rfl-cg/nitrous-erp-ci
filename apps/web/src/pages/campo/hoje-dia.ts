// O dia do vendedor, sem tela (AG-11; CEL-03): as leituras (rota, agenda, oportunidades, metas, fila), os números do dia e o
// «Concluir». A tela do computador e do tablet (`Hoje.tsx`) e a do celular (`HojeCelular.tsx`) desenham o que sai daqui.
import { useQueryClient } from "@tanstack/react-query";
import { hojeISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { escopoDe } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useCan, useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { abertosDaAgenda, oportunidadesDevidas, paradaFeita, resumirDia, retornosDoDia, type ItemAgenda, type ItemDia } from "./hoje-regras";
import { enfileirarConclusao, useAgendaCampo, useConclusoesNaFila, useOportunidadesCampo } from "./hoje-local";
import { useGerarRoteiro, useRotaCampo } from "./rota-local";
import { useCheckinDaRota } from "./checkin-fluxo";
import { useMetasCampo } from "./meta-falta";
import { faltaDaMeta } from "./meta-regras";

export function useDiaDoVendedor() {
  const { data: me } = useMe();
  const can = useCan();
  const toast = useToast();
  const rede = useRede();
  const qc = useQueryClient();
  const e = me ? escopoDe(me) : undefined;
  const hoje = hojeISO();
  const podeRota = can("rotas.visitar");
  const podeAgenda = can("agenda.ver");
  const rota = useRotaCampo(podeRota ? e : undefined);
  const agenda = useAgendaCampo(e, podeAgenda);
  // sem cadastro de funcionário (conta de gestor sem vendedor) a leitura não teria filtro e traria as oportunidades de todos: o «meu dia» fica sem elas
  const oport = useOportunidadesCampo(e, me?.funcionario_id ?? undefined, podeRota && !!me?.funcionario_id);
  const naFila = useConclusoesNaFila(e);
  useGerarRoteiro(e, { isLoading: rota.isLoading, refetch: rota.refetch }); // VU-01: traz as atrasadas e as da frequência sem abrir «Minha rota»
  // erro-silencioso: a linha da meta é um extra do dia; sem ela «Hoje» fica como era, e «Metas e ranking» mostra o erro da leitura
  const metas = useMetasCampo(e, podeRota && !!me?.funcionario_id);
  const checkin = useCheckinDaRota(e, rota.rota, rota.dias);

  const paradas = rota.hoje?.paradas ?? [];
  const temMeta = !!faltaDaMeta(metas.data, hoje);
  const tarefas = abertosDaAgenda(agenda.itens, "tarefa", hoje, naFila);
  const retornos = retornosDoDia(abertosDaAgenda(agenda.itens, "retorno", hoje, naFila), oportunidadesDevidas(oport.itens, hoje));
  const resumo = resumirDia(paradas, retornos, tarefas);
  const atual = paradas.find((p) => !paradaFeita(p));
  const feitas = paradas.filter(paradaFeita).length;
  const carregando = (podeRota && rota.isLoading) || (podeAgenda && agenda.isLoading) || (podeRota && oport.isLoading);
  const semNada = !carregando && paradas.length === 0 && retornos.length === 0 && tarefas.length === 0;
  const atualizando = rota.isFetching || agenda.isFetching || oport.isFetching;

  const concluir = async (it: ItemDia) => {
    const ag = it.item;
    if (!e || !ag) return;
    try {
      await enfileirarConclusao(e, { id: ag.id, ocorrencia: ag.ocorrencia || undefined });
      // tira já da lista guardada, para o item não voltar por um instante enquanto a releitura chega
      qc.setQueriesData<ItemAgenda[]>({ queryKey: ["campo", "hoje", "agenda"] }, (v) => v?.filter((x) => !(x.id === ag.id && (x.ocorrencia || "") === (ag.ocorrencia || ""))));
      toast(rede.online ? (ag.tipo === "retorno" ? "Retorno concluído" : "Tarefa concluída") : "Concluído neste aparelho · será enviado após a reconexão");
    } catch (x) {
      toast(msgErroSimples(x, "Não foi possível concluir."), "erro");
    }
  };
  const atualizar = () => void Promise.all([podeRota && rota.refetch(), podeAgenda && agenda.refetch(), podeRota && oport.refetch()]);

  return {
    me, can, rede, e, hoje, podeRota, podeAgenda,
    /** Nem rota nem agenda: não há «Hoje». */
    semAcesso: !!me && !podeRota && !podeAgenda,
    rota, agenda, oport, metas, checkin,
    paradas, temMeta, tarefas, retornos, resumo, atual, feitas, carregando, semNada, atualizando,
    concluir, atualizar,
  };
}

export type DiaDoVendedor = ReturnType<typeof useDiaDoVendedor>;
