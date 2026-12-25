// Pedido em passos (LX-20): Cliente → Produtos → Pagamento → Salvar, com trava, em todos os aparelhos.
// Prévia aprovada: design/pedido-passos-preview.html. Aqui ficam só as peças de apresentação (trilha, resumo, confirmação do
// pagamento e revisão); o estado e as regras de cada passo ficam em `Form.tsx`, que continua dono de todos os campos de antes.
import { ArrowRight, Check, CheckCircle, CreditCard, Lock, PencilSimple } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import "./passos.css";

export const NOMES_PASSOS = ["Cliente", "Produtos", "Pagamento", "Salvar"] as const;

/** Códigos de regra (`problem.type`, ROB-64) que o código de gerente libera: o campo «Código de gerente» aparece e a pessoa volta ao pagamento. */
export const CODIGOS_DE_GERENTE = ["limite-credito", "abaixo-custo", "codigo-gerente-exigido"];

/** Passo (0 a 3) que mostra o campo ou o erro de cada nome de campo que o servidor devolve; `codigos` são os códigos de regra do erro (nunca a frase). */
export function passoDoErro(campos: string[], codigos: string[]): number | null {
  if (codigos.some((c) => CODIGOS_DE_GERENTE.includes(c))) return 2;
  const ordem = ["cliente_id", "numero", "data", "situacao_id", "vendedor_id", "canal_id", "centro_custo_id", "prazo_entrega", "validade", "validade_ate", "aos_cuidados", "introducao", "campos_extras"];
  for (const c of campos) {
    if (c.startsWith("itens") || c === "frete" || c.startsWith("transportadora") || c.startsWith("endereco")) return 1;
    if (c === "desconto" || c === "codigo_gerente" || c === "cliente_bloqueado" || c.startsWith("condicao") || c.startsWith("parcelas") || c.startsWith("forma")) return 2;
    if (c.startsWith("observacoes")) return 3;
    if (ordem.includes(c) || c.startsWith("campos_extras")) return 0;
  }
  // campo que não está nas listas: os dados da venda ficam no passo 1 (o Form abre «Dados»), melhor que ficar só com a faixa vermelha
  return campos.length > 0 ? 0 : null;
}

type PassoVisao = { sub: string; ok: boolean };

/** A trilha: feito (✓), atual e travado (cadeado). Livre = todos os passos antes dele estão completos (ou o pedido já existe). */
export function Trilha({ passos, atual, livre, aoIr }: { passos: PassoVisao[]; atual: number; livre: (i: number) => boolean; aoIr: (i: number) => void }) {
  return (
    <ol className="trilha" aria-label="Passos do pedido">
      {NOMES_PASSOS.map((nome, i) => {
        const agora = i === atual;
        const pode = livre(i);
        const feito = !agora && passos[i].ok && pode;
        return (
          <li key={nome}>
            <button
              type="button"
              className={`${feito ? "feito" : ""} ${agora ? "agora" : ""}`}
              aria-current={agora ? "step" : undefined}
              aria-disabled={pode ? undefined : true}
              data-testid={`passo-${i + 1}`}
              data-estado={agora ? "atual" : feito ? "feito" : pode ? "livre" : "travado"}
              onClick={() => aoIr(i)}
            >
              <span className="c" aria-hidden="true">
                {feito ? <Check weight="bold" className="ic" /> : pode ? i + 1 : <Lock className="ic" />}
              </span>
              <b>
                <span className="sr-only">Passo {i + 1}: </span>
                {nome}
              </b>
              <small>{passos[i].sub}</small>
            </button>
          </li>
        );
      })}
    </ol>
  );
}

export type ResumoDados = { cliente: string; produtos: string; servicos: string; frete: string; desconto: string; total: string; pagamento: string; faltas: string[] };

/** Resumo fixo ao lado da trilha (só no computador): cliente, valores, pagamento e o que falta. */
export function ResumoLado({ d }: { d: ResumoDados }) {
  const linha = (rotulo: string, valor: string, num = true) => (
    <div className="rl">
      <span>{rotulo}</span>
      <b className={num ? "num" : ""}>{valor}</b>
    </div>
  );
  return (
    <aside className="card resumo-p" aria-label="Resumo do pedido" data-testid="resumo-pedido">
      <h3>Resumo</h3>
      {linha("Cliente", d.cliente, false)}
      {linha("Produtos", d.produtos)}
      {linha("Serviços", d.servicos)}
      {linha("Frete", d.frete)}
      {linha("Desconto", d.desconto)}
      <div className="rl tot">
        <span>Valor total</span>
        <b className="num">{d.total}</b>
      </div>
      {linha("Pagamento", d.pagamento, false)}
      {d.faltas.length > 0 ? (
        <div className="faltas">
          {d.faltas.map((f) => (
            <span className="falta" key={f}>
              <ArrowRight className="ic" />
              {f}
            </span>
          ))}
        </div>
      ) : (
        <div className="note ok" style={{ fontSize: "var(--fs-md)" }}>
          <Check className="ic" />
          <span>Tudo pronto para salvar.</span>
        </div>
      )}
    </aside>
  );
}

/** «Confirmar pagamento»: a condição que vem do cliente ou da empresa só vale depois de confirmada de propósito. */
export function ConfirmaPagamento({ confirmado, resumo, aoConfirmar }: { confirmado: boolean; resumo: string; aoConfirmar: () => void }) {
  if (confirmado)
    return (
      <div className="confirma ok" data-testid="pagamento-confirmado" role="status">
        <CheckCircle className="ic lg" />
        <span className="tx">
          <b>Pagamento confirmado</b>
          {resumo}. Mudar itens, frete ou desconto pede para confirmar de novo.
        </span>
      </div>
    );
  return (
    <div className="confirma" data-testid="pagamento-a-confirmar">
      <CreditCard className="ic lg" />
      <span className="tx">
        <b>Confirme o pagamento para seguir</b>
        {resumo}.
      </span>
      <button type="button" className="btn primary" onClick={aoConfirmar} data-testid="confirmar-pagamento">
        <Check className="ic" />
        Confirmar
      </button>
    </div>
  );
}

export type BlocoRevisao = { titulo: string; passo: number; corpo: ReactNode };

/** Revisão do passo 4: um bloco por passo, cada um com «Editar» que volta ao passo. */
export function Revisao({ blocos, aoEditar }: { blocos: BlocoRevisao[]; aoEditar: (passo: number) => void }) {
  return (
    <div className="rev" data-testid="revisao-pedido">
      {blocos.map((b) => (
        <div className="rev-b" key={b.titulo}>
          <h3>{b.titulo}</h3>
          <div className="v">{b.corpo}</div>
          <button type="button" className="btn sm ed" onClick={() => aoEditar(b.passo)} aria-label={`Editar ${b.titulo.toLowerCase()}`}>
            <PencilSimple className="ic" />
            Editar
          </button>
        </div>
      ))}
    </div>
  );
}
