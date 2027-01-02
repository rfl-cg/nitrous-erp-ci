// A conta do limite de crédito no navegador (pura, testada em node). O servidor entrega a conta pronta no Cliente 360
// (`credito`); quem só tem o cadastro aberto usa `creditoDoCadastro`, no mesmo formato.

/**
 * Quanto ainda cabe no limite de crédito (negativo = acima do limite); `null` = sem limite definido. `zeroVale` é o
 * `limite_zero_vale` do servidor: com ele, o limite cadastrado zero é um limite de R$ 0,00.
 */
export function creditoDisponivel(limite: string | undefined, emUso: string | undefined, zeroVale?: boolean): number | null {
  const l = Number(limite);
  if (zeroVale && !(l > 0)) return 0 - (Number(emUso) || 0);
  if (!limite || !Number.isFinite(l) || l <= 0) return null;
  return l - (Number(emUso) || 0);
}

type CadastroComCredito = {
  limite_credito?: string | null;
  limite_em_uso: string;
  limite_comprometido: string;
  /** Na rede (matriz e filiais) o limite que vale é o da rede; o «em uso» e o comprometido já vêm somados dela. */
  rede?: { limite: string } | null;
};

/**
 * Limite cadastrado zero: a conta (do cadastro ou do Cliente 360) chega sem limite. Quando o servidor diz que o zero vale
 * (`limite_zero_vale`: a política de venda ativa de quem consulta o aplica), o limite é R$ 0,00 e não há crédito disponível.
 */
export function comLimiteZero<C extends { limite?: string | null; disponivel?: string | null }>(conta: C, zeroVale: boolean | undefined): C {
  return zeroVale && !conta.limite ? { ...conta, limite: "0.00", disponivel: "0.00" } : conta;
}

/** Limite, o que o ocupa (contas em aberto e vendas aprovadas sem financeiro) e o disponível, como `credito` do servidor. */
export function creditoDoCadastro(d: CadastroComCredito): { limite: string | null; em_uso: string; disponivel: string | null } {
  const limite = (d.rede ? d.rede.limite : d.limite_credito) || undefined;
  const emUso = ((Number(d.limite_em_uso) || 0) + (Number(d.limite_comprometido) || 0)).toFixed(2);
  const sobra = creditoDisponivel(limite, emUso);
  return { limite: sobra === null ? null : limite!, em_uso: emUso, disponivel: sobra === null ? null : Math.max(0, sobra).toFixed(2) };
}
