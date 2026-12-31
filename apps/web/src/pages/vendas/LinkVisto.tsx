import { Eye, EyeSlash } from "@phosphor-icons/react";
import { msgFixa } from "../../lib/erro";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { dataHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Switch, useToast } from "../../ui/ui";
import { ETAPA, type Etapa } from "./comum";

/**
 * CRM-G12: «visto em» do link do orçamento (primeira e última abertura, quantas sessões) e o interruptor «não rastrear».
 * Só conta quem abriu a página de verdade (robôs de e-mail e pré-visualizações não contam).
 */
export function LinkVisto({ etapa, id }: { etapa: Etapa; id: string }) {
  const E = ETAPA[etapa];
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const chave = ["pedido-visto", id];
  const v = useQuery({ queryKey: chave, enabled: etapa === "orcamento", queryFn: () => api.call(api.client.GET(`${E.api}/{id}/visto` as "/orcamentos/{id}/visto", { params: { path: { id } } })) });
  if (etapa !== "orcamento" || v.isError || !v.data) return null;
  const d = v.data;
  const alternar = async (naoRastrear: boolean) => {
    try {
      const novo = await api.call(api.client.PUT(`${E.api}/{id}/visto/rastreio` as "/orcamentos/{id}/visto/rastreio", { params: { path: { id } }, body: { nao_rastrear: naoRastrear } }));
      qc.setQueryData(chave, novo);
    } catch (e) {
      toast(msgFixa(e, "Não foi possível alterar o rastreio do link."), "erro");
    }
  };
  return (
    <div className="link-visto" data-testid="link-visto">
      <div className="link-visto-resumo">
        {d.nao_rastrear ? <EyeSlash className="ic" /> : <Eye className="ic" />}
        <span>
          {d.nao_rastrear
            ? "Rastreio desativado: novas aberturas não são registradas."
            : d.vezes === 0
              ? "O cliente ainda não abriu o link."
              : `Aberto ${d.vezes === 1 ? "1 vez" : `${d.vezes} vezes`} · primeira em ${dataHoraBR(d.primeira_em)} · última em ${dataHoraBR(d.ultima_em)}`}
        </span>
      </div>
      {d.nao_rastrear && d.vezes > 0 && (
        <small className="muted">
          Antes disso: {d.vezes === 1 ? "1 abertura" : `${d.vezes} aberturas`}, a última em {dataHoraBR(d.ultima_em)}.
        </small>
      )}
      {can(`${E.perm}.editar`) && (
        <div className="cfg-row">
          <div>
            <b>Não rastrear este link</b>
            <small>Desativa o «visto em» e o aviso no sino</small>
          </div>
          <Switch checked={d.nao_rastrear} onChange={(x) => void alternar(!!x)} label="Não rastrear este link" />
        </div>
      )}
    </div>
  );
}
