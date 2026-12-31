// «Mais opções do pedido» no celular (CEL-05): cupom, frete e observação interna, com as regras do formulário completo. O cupom
// quem calcula é o sistema (`SincronizaCupom`); sem conexão ele não se aplica agora, e o pedido segue sem esperar.
import { brl } from "../../../lib/format";
import { useRede } from "../../../lib/offline/rede";
import { useCarrinho } from "../carrinho";

export function CamposDoCelular() {
  const c = useCarrinho();
  const online = useRede().online;
  const calculo = c.cupomCalculo;
  const emDia = c.cupomDesconto > 0;
  const aviso = !c.cupom
    ? online ? "Código de desconto, se o cliente tiver." : "O cupom exige conexão. O pedido pode ser enviado sem ele."
    : calculo?.erro
      ? calculo.erro
      : emDia
        ? `Cupom aplicado: − ${brl(c.cupomDesconto)}`
        : online ? "Conferindo o cupom…" : "Sem conexão: o desconto do cupom é calculado no envio, e o total é confirmado com você.";
  return (
    <>
      <div className="cp-fld">
        <label htmlFor="cc-frete">Valor do frete</label>
        <input id="cc-frete" name="frete" inputMode="decimal" enterKeyHint="done" autoComplete="off" placeholder="0,00" value={c.frete} onChange={(e) => c.definirMais({ frete: e.target.value.replace(/[^\d,]/g, "") })} data-testid="campo-frete" />
      </div>
      <div className="cp-fld">
        <label htmlFor="cc-cupom">Cupom de desconto</label>
        <input id="cc-cupom" name="cupom" autoCapitalize="characters" autoCorrect="off" spellCheck={false} autoComplete="off" maxLength={30} disabled={!online && !c.cupom} value={c.cupom} aria-describedby="cc-cupom-aviso" onChange={(e) => c.definirMais({ cupom: e.target.value.toUpperCase().replace(/\s/g, "") || undefined, cupom_calculo: undefined })} data-testid="campo-cupom" />
        <small id="cc-cupom-aviso" role="status" className={calculo?.erro ? "cc-erro" : undefined}>{aviso}</small>
      </div>
      <div className="cp-fld">
        <label htmlFor="cc-obs-interna">Observação interna</label>
        <textarea id="cc-obs-interna" name="observacoes_internas" rows={3} maxLength={4000} value={c.observacoesInternas} placeholder="Uso interno, não sai na impressão" onChange={(e) => c.definirMais({ observacoes_internas: e.target.value })} data-testid="campo-obs-interna" />
      </div>
    </>
  );
}
