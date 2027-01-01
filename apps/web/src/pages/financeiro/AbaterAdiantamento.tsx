import { useQuery } from "@tanstack/react-query";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { useFecharComPergunta } from "../../ui/celular/useFecharComPergunta";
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
  const celular = useModoUI() === "celular";
  const maximo = Math.min(parseNum(lanc.saldo), parseNum(disponivel));
  const prefixo = `fin-abater:${lanc.id}`;
  const [valor, setValor] = useEstadoDaTela(`${prefixo}:valor`, n2(maximo));
  const [data, setData] = useEstadoDaTela(`${prefixo}:data`, hoje());
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${prefixo}:erros`, {});
  const [tocou, setTocou] = useEstadoDaTela(`${prefixo}:tocou`, false);
  const limpar = () => {
    setValor(n2(maximo));
    setData(hoje());
    setErros({});
    setTocou(false);
  };
  useReiniciarNaTela(`${prefixo}:chave`, [lanc.id, lanc.saldo, disponivel], limpar);
  const fecharLimpo = () => {
    limpar();
    onClose();
  };
  const guarda = useFecharComPergunta(celular && tocou, fecharLimpo);
  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela(`${prefixo}:salvar`, async () => {
    setErros({});
    try {
      const r = await api.call(api.client.POST("/financeiro/contas-a-pagar/{id}/abater-adiantamento", { params: { path: { id: lanc.id } }, body: { valor, data } }));
      toast(r.saldo === "0.00" ? `Conta nº ${lanc.numero} quitada com o adiantamento` : `Adiantamento abatido · restam ${brl(r.saldo)}`);
      limpar();
      onDone();
    } catch (e) {
      setErros(errosDe(e));
    }
  });
  return (
    <Modal
      open
      onClose={guarda.pedir}
      title={`Abater adiantamento · conta nº ${lanc.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={guarda.pedir}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="abater-confirmar">
            Abater
          </button>
        </>
      }
    >
      <span ref={guarda.ref} hidden />
      {guarda.node}
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {lanc.descricao} · saldo em aberto <b className="num">{brl(lanc.saldo)}</b> · adiantamento disponível <b className="num">{brl(disponivel)}</b>
      </p>
      {erros._ && <div className="note warn">{erros._}</div>}
      <div className="fgrid g2">
        <Field label="Valor a abater (R$)" req error={erros.valor} hint="Não há saída de dinheiro: apenas o saldo da conta a pagar diminui">
          <Input inputMode="decimal" value={valor} onChange={(e) => (setTocou(true), setValor(e.target.value))} data-testid="abater-valor" />
        </Field>
        <Field label="Data" req error={erros.data}>
          <Input type="date" value={data} onChange={(e) => (setTocou(true), setData(e.target.value))} />
        </Field>
      </div>
    </Modal>
  );
}
