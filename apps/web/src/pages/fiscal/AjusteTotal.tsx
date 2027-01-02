import { useState } from "react";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { useSaidaDaFolha } from "./folha";
import { num as numero, type Nota, type NotaInput } from "./comum";
import { decimalApi } from "../../lib/numeros";
import { Field, Input, Modal } from "../../ui/ui";

export type NotaAjusteTotal = NonNullable<NotaInput["ajuste_total"]>;
const CAMPOS = [["frete", "Frete (R$)"], ["seguro", "Seguro (R$)"], ["desconto", "Desconto (R$)"], ["outras", "Outras despesas (R$)"]] as const;

/**
 * «Ajustar total» (design/fiscal-preview.html): o valor da nota inteira em frete, seguro, desconto e outras despesas. O rateio pelos
 * itens é feito no servidor; só vai o que a pessoa mexeu, para não desfazer o que foi digitado item a item nos outros campos.
 */
export function AjusteTotalModal({ totais, onFechar, onAplicar }: { totais?: Nota["totais"]; onFechar: () => void; onAplicar: (a: NotaAjusteTotal) => Promise<Record<string, string> | null> }) {
  const [mexidos, setMexidos] = useEstadoDaTela<NotaAjusteTotal>("ajuste-total:mexidos", {});
  const [erros, setErros] = useState<Record<string, string>>({});
  const [aplicando, setAplicando] = useState(false);
  const aplicar = async () => {
    const ajuste = Object.fromEntries(Object.entries(mexidos).map(([k, v]) => [k, decimalApi(v || "0")])) as NotaAjusteTotal;
    if (Object.keys(ajuste).length === 0) return fechar();
    setAplicando(true);
    const falhas = await onAplicar(ajuste);
    setAplicando(false);
    if (falhas) setErros(falhas);
    else fechar();
  };
  // fechar ou aplicar descarta o digitado; a troca de vista (giro) não passa por aqui
  const fechar = () => {
    setMexidos({});
    onFechar();
  };
  const saida = useSaidaDaFolha(Object.keys(mexidos).length > 0, fechar);
  return (
    <>
    <Modal
      open
      onClose={saida.fechar}
      title="Ajustar total da nota"
      footer={
        <>
          <button className="btn ghost" onClick={saida.fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={aplicar} disabled={aplicando} data-testid="aplicar-ajuste">
            {aplicando ? "Aplicando…" : "Aplicar"}
          </button>
        </>
      }
    >
      <p className="muted" style={{ marginTop: 0 }}>O valor é rateado pelos itens, na proporção do valor dos produtos, e os impostos são recalculados.</p>
      <div className="fgrid">
        {CAMPOS.map(([k, rotulo]) => (
          <Field key={k} label={rotulo} error={erros[`ajuste_total.${k}`]}>
            <Input kind="decimal" className="num" inputMode="decimal" value={mexidos[k] ?? (numero(totais?.[k]) ? totais![k] : "")} onChange={(ev) => setMexidos({ ...mexidos, [k]: ev.target.value })} aria-label={rotulo} />
          </Field>
        ))}
      </div>
      {saida.marca}
    </Modal>
    {saida.node}
    </>
  );
}
