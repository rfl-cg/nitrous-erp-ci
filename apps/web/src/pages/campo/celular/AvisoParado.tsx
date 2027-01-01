// «Pedido sem alterações» no celular (CEL-05): o mesmo aviso no catálogo, nas etapas do pedido e na folha dos itens.
export function AvisoParado({ aoContinuar, aoDescartar }: { aoContinuar: () => void; aoDescartar: () => void }) {
  return (
    <div className="cp-aviso" role="status" data-testid="campo-parado">
      <b>Pedido sem alterações</b>
      <span>O pedido está salvo, mas sem alterações há mais de 8 horas.</span>
      <div className="cp-aviso-ac">
        <button type="button" className="btn primary" onClick={aoContinuar}>Continuar este pedido</button>
        <button type="button" className="btn" onClick={aoDescartar}>Descartar</button>
      </div>
    </div>
  );
}
