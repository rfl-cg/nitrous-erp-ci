import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { api } from "../../../lib/session";
import { Field, Select } from "../../../ui/ui";
import { ErroOpcoes } from "../../../ui/ErroCarregar";

/** Combinações de cIndOp e cClassTrib que o NBS aceita na data (X-12b). Só leitura. */
export const useOpcoesIBSCBS = (nbs: string, data?: string) =>
  useQuery({
    queryKey: ["nfse-ibscbs-opcoes", nbs, data ?? ""],
    enabled: nbs.length === 9,
    staleTime: 5 * 60_000,
    queryFn: () => api.call(api.client.GET("/fiscal/nfse/ibscbs/opcoes", { params: { query: { nbs, data } } })),
  });

/**
 * Escolha do cIndOp e do cClassTrib do IBS/CBS da NFS-e. Só aparece quando o NBS tem mais de uma combinação válida e a loja envia IBS/CBS
 * (ou já há uma escolha gravada): NBS de combinação única não muda nada na tela. Uma escolha que deixou de valer (NBS ou data trocados) é limpa.
 */
export function EscolhaIBSCBS({ nbs, data, indOp, classTrib, onChange, ativo, erro, testid = "nfse-ibscbs" }: { nbs: string; data?: string; indOp: string; classTrib: string; onChange: (indOp: string, classTrib: string) => void; ativo: boolean; erro?: string; testid?: string }) {
  const q = useOpcoesIBSCBS(nbs, data);
  const opcoes = q.data?.opcoes ?? [];
  const valor = indOp && classTrib ? `${indOp}|${classTrib}` : "";
  const noLista = opcoes.some((o) => `${o.indicador_operacao}|${o.classificacao}` === valor);

  // NBS ou data mudaram e a escolha não vale mais: limpa, para o servidor não recusar a nota por um valor que a pessoa nem vê.
  useEffect(() => {
    if (q.data && valor && !noLista) onChange("", "");
  }, [q.data, valor, noLista, onChange]);

  const escolhida = opcoes.find((o) => `${o.indicador_operacao}|${o.classificacao}` === valor);
  // as combinações nunca carregaram: avisa em vez de sumir com o campo (TD-ERRO-LISTAS-c)
  if (!q.data && q.isError && (ativo || valor))
    return (
      <div style={{ gridColumn: "1 / -1" }}>
        <ErroOpcoes q={q} oque="as operações do IBS/CBS deste NBS" />
      </div>
    );
  if (!q.data || !q.data.escolha_obrigatoria || (!ativo && !valor)) return null;
  return (
    <>
      <Field label="Operação do IBS/CBS (cIndOp e cClassTrib)" req span={2} error={erro} hint={`O NBS ${nbs} tem ${q.data.total} combinações válidas; o cIndOp depende da operação. A seleção é informada na DPS.`}>
        <Select
          value={valor}
          onChange={(ev) => {
            const [i, c] = ev.target.value.split("|");
            onChange(i ?? "", c ?? "");
          }}
          placeholder="Selecione a operação"
          options={opcoes.map((o) => ({ value: `${o.indicador_operacao}|${o.classificacao}`, label: `${o.tipo_operacao} (cIndOp ${o.indicador_operacao} · cClassTrib ${o.classificacao})` }))}
          aria-label="Operação do IBS/CBS"
          data-testid={`${testid}-select`}
        />
      </Field>
      {escolhida && (
        <p className="muted ibscbs-detalhe" style={{ gridColumn: "1 / -1" }} data-testid={`${testid}-detalhe`}>
          {escolhida.classificacao_descricao} · Incidência: {escolhida.local_incidencia} · CST {escolhida.cst}
        </p>
      )}
    </>
  );
}
