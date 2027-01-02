// A conta do limite de crédito no navegador (pura, testada em node). O servidor entrega a conta pronta no Cliente 360
// (`credito`); quem só tem o cadastro aberto usa `creditoDoCadastro`, no mesmo formato.

/** Quanto ainda cabe no limite de crédito (negativo = acima do limite); `null` = sem limite definido. */
export function creditoDisponivel(limite: string | undefined, emUso: string | undefined): number | null {
  const l = Number(limite);
  if (!limite || !Number.isFinite(l) || l <= 0) return null;
  return l - (Number(emUso) || 0);
}

type CadastroComCredito = {
  limite_credito?: string | null;
  limite_em_uso: string;
  limite_comprometido: string;
  /** Na rede (matriz e filiais) o limite que vale é o da rede; o «em uso» e o comprometido já vêm somados dela. */
  rede?: { limite: string } | null;
  /** O limite cadastrado é zero e a política de venda ativa de quem consulta o aplica: vale R$ 0,00. Sem isso, zero é «sem limite». */
  limite_zero_vale?: boolean;
};

const limiteDoCadastro = (d: CadastroComCredito) => (d.rede ? d.rede.limite : d.limite_credito) || undefined;
const usadoDoCadastro = (d: CadastroComCredito) => ((Number(d.limite_em_uso) || 0) + (Number(d.limite_comprometido) || 0)).toFixed(2);

/** O que ainda cabe no limite deste cadastro (negativo = acima do limite); `null` = sem limite. */
export function sobraDoCadastro(d: CadastroComCredito): number | null {
  const emUso = usadoDoCadastro(d);
  return creditoDisponivel(limiteDoCadastro(d), emUso) ?? (d.limite_zero_vale ? 0 - Number(emUso) : null);
}

/** Limite, o que o ocupa (contas em aberto e vendas aprovadas sem financeiro) e o disponível, como `credito` do servidor. */
export function creditoDoCadastro(d: CadastroComCredito): { limite: string | null; em_uso: string; disponivel: string | null } {
  const sobra = sobraDoCadastro(d);
  const limite = limiteDoCadastro(d);
  return {
    limite: sobra === null ? null : Number(limite) > 0 ? limite! : "0.00",
    em_uso: usadoDoCadastro(d),
    disponivel: sobra === null ? null : Math.max(0, sobra).toFixed(2),
  };
}
