/** O que significa cada opção do Simples na Reforma Tributária (regime do IBS/CBS e atividade). */
export default function AjudaSimplesRTC() {
  return (
    <div className="fgrid">
      <div>
        <h4>Regime do IBS/CBS</h4>
        <dl>
          <dt>Não informar (padrão)</dt>
          <dd>A empresa do Simples paga o IBS e a CBS dentro do Simples, no DAS. É o caso da maioria das lojas. Para o regime normal sem pedido pendente, também é este.</dd>
          <dt>1 · Simples com regime regular</dt>
          <dd>A empresa é do Simples, mas escolheu pagar o IBS e a CBS por fora, como no regime normal (para o cliente empresa aproveitar o crédito). Só o contador sabe se houve essa escolha.</dd>
          <dt>2, 3 e 4 · Simples pendente</dt>
          <dd>Só no regime normal (CRT 3): a empresa pediu para entrar no Simples e a Receita ainda não respondeu. 2 = pedido comum; 3 = pedido com excesso de sublimite; 4 = pedido com opção pelo regime regular.</dd>
        </dl>
      </div>
      <div>
        <h4>Atividade do Simples</h4>
        <dl>
          <dt>01 · Revenda e industrializados</dt>
          <dd>Venda de mercadorias compradas para revender, ou de produtos que a própria empresa fabrica.</dd>
          <dt>02 · Outros bens, sem ICMS</dt>
          <dd>Venda de bens que não têm ICMS.</dd>
          <dt>03 e 04 · Zona Franca de Manaus</dt>
          <dd>Industrialização com incentivo na Zona Franca de Manaus. Só para indústrias de lá; o contador diz qual dos dois.</dd>
          <dt>90 · Não tributável</dt>
          <dd>Operações sem venda: devolução, transferência entre lojas, remessa, bonificação.</dd>
          <dt>Não informado</dt>
          <dd>A nota sai sem o código. A SEFAZ aceita, mas a partir de 2027 a Receita usa este código para calcular o IBS e a CBS do Simples.</dd>
        </dl>
      </div>
    </div>
  );
}
