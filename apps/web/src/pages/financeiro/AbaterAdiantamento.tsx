import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { Field, Input, Modal, useToast } from "../../ui/ui";
import { ErroOpcoes, type ConsultaComErro } from "../../ui/ErroCarregar";
import { errosDe, hoje } from "./comum";
import { n2, parseNum } from "../../lib/numeros";

/** FIN-10: crédito de adiantamento do fornecedor (0 quando não há). Só consulta quando a conta tem fornecedor. */
export function useSaldoAdiantamento(fornecedorId: string | undefined, ligado: boolean) {
  return useQuery({
    enabled: ligado && !!fornecedorId,
    queryKey: ["fin-adiantamento-saldo", fornecedorId],
    queryFn: () => api.call(api.client.GET("/financeiro/adiantamentos/saldo", { params: { query: { fornecedor_id: fornecedorId! } } })),
    retry: false,
  });
}

/** O saldo do adiantamento não carregou (TD-ERRO-LISTAS-d): sem isto o crédito do fornecedor sumia, como se fosse zero. */
export const ErroSaldoAdiantamento = ({ q }: { q: ConsultaComErro }) => <ErroOpcoes q={q} oque="o adiantamento do fornecedor" />;

/** Abate o adiantamento do fornecedor no saldo da conta a pagar: não sai dinheiro de novo. */
export function AbaterAdiantamentoModal({ lanc, disponivel, onClose, onDone }: { lanc: { id: string; numero: number; saldo: string; descricao: string }; disponivel: string; onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const maximo = Math.min(parseNum(lanc.saldo), parseNum(disponivel));
  const [valor, setValor] = useState(n2(maximo));
  const [data, setData] = useState(hoje());
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const salvar = async () => {
    setErros({});
    setSalvando(true);
    try {
      const r = await api.call(api.client.POST("/financeiro/contas-a-pagar/{id}/abater-adiantamento", { params: { path: { id: lanc.id } }, body: { valor, data } }));
      toast(r.saldo === "0.00" ? `Conta nº ${lanc.numero} quitada com o adiantamento` : `Adiantamento abatido · restam ${brl(r.saldo)}`);
      onDone();
    } catch (e) {
      setErros(errosDe(e));
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={`Abater adiantamento · conta nº ${lanc.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="abater-confirmar">
            Abater
          </button>
        </>
      }
    >
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {lanc.descricao} · saldo em aberto <b className="num">{brl(lanc.saldo)}</b> · adiantamento disponível <b className="num">{brl(disponivel)}</b>
      </p>
      {erros._ && <div className="note warn">{erros._}</div>}
      <div className="fgrid g2">
        <Field label="Valor a abater (R$)" req error={erros.valor} hint="Não há saída de dinheiro: apenas o saldo da conta a pagar diminui">
          <Input inputMode="decimal" value={valor} onChange={(e) => setValor(e.target.value)} data-testid="abater-valor" />
        </Field>
        <Field label="Data" req error={erros.data}>
          <Input type="date" value={data} onChange={(e) => setData(e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}
