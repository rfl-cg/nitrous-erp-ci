import { VER_CREDITO } from "../../lib/permissoes";
import { ApiError, ehProblema, type Schemas } from "@nitrous/api-client";
import { Printer, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { numeroCasas } from "../../lib/numeros";
import { imprimirDocumento } from "../../lib/documentos";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { buscarClientesCadastro, buscarFornecedores, buscarTransportadoras, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { avisoPopupBloqueado } from "../../lib/format";
import { errosDeCampos } from "../../lib/erro";
import { Tabs, useConfirm, useToast } from "../../ui/ui";
import { OQUE } from "../../lib/nomes-apoio";
import type { OpcoesAviso } from "../../lib/query-client";
import { BuscaSelect } from "../itens/comum";
import "./financeiro.css";
import { PessoaSugerida } from "../../ui/Sugestao";

export { CORES, dataBRd, hoje, periodoDoMes, PeriodoPicker, SituacaoSelo, VazioPeriodo, type Periodo } from "../estoque/comum";

/** Percentuais de rateio mantêm as quatro casas gravadas pela API. */
export const n4 = (valor: number) => Number.isFinite(valor) ? numeroCasas(valor, 4) : "";

export type Tipo = "pagar" | "receber";

/** FIN-01: «Imprimir recibo» (lançamento quitado, pagar e receber) e «Imprimir fatura» (só receber, não cancelado) no ⋮ da lista e do Ver. */
export function ItensImpressao({ tipo, id, status, fechar }: { tipo: Tipo; id: string; status: string; fechar: () => void }) {
  const can = useCan();
  const toast = useToast();
  const podeImp = usePodeImprimir();
  if (!can(`financeiro.${tipo}.ver`) || !podeImp(`financeiro.${tipo}`)) return null;
  const abrir = (modelo: "recibo" | "fatura") => (fechar(), imprimirDocumento(`/imprimir/${modelo}?tipo=${tipo}&id=${id}`, undefined, avisoPopupBloqueado(toast)));
  return (
    <>
      {tipo === "receber" && status !== "cancelado" && (
        <button className="it" onClick={() => abrir("fatura")} data-testid="imprimir-fatura">
          <Printer className="ic" />
          Imprimir fatura
        </button>
      )}
      {status === "confirmado" && (
        <button className="it" onClick={() => abrir("recibo")} data-testid="imprimir-recibo">
          <Printer className="ic" />
          Imprimir recibo
        </button>
      )}
    </>
  );
}
export const ROTA: Record<Tipo, string> = { pagar: "/financeiro/contas-a-pagar", receber: "/financeiro/contas-a-receber" };
export const TITULO: Record<Tipo, string> = { pagar: "Contas a pagar", receber: "Contas a receber" };

export type Lanc = Schemas["LancamentoResumo"];

/** Valor dos relatórios: sem R$, com "−" nos negativos e "0,00" no zero. */
export const mv = (valor: string | number | null | undefined) => {
  const n = Number(valor ?? 0);
  return n < 0 ? `−${numeroCasas(-n, 2)}` : numeroCasas(n, 2);
};

/** Abas do módulo Financeiro (as mesmas opções do submenu do dock). */
export function FinTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const items = [
    { value: "/financeiro/contas-a-pagar", label: "Contas a pagar", perm: "financeiro.pagar.ver" },
    { value: "/financeiro/contas-a-receber", label: "Contas a receber", perm: "financeiro.receber.ver" },
    { value: "/financeiro/contas-fixas", label: "Contas fixas", perm: "financeiro.pagar.ver" },
    { value: "/financeiro/transferencia", label: "Transferências", perm: "financeiro.pagar.ver" },
    { value: "/financeiro/conciliacao", label: "Conciliação bancária", perm: "financeiro.pagar.ver" },
    { value: "/financeiro/adiantamentos", label: "Adiantamentos", perm: "financeiro.pagar.ver" },
    { value: "/financeiro/credito-cliente", label: "Crédito do cliente", perm: "financeiro.receber.ver" },
    { value: "/financeiro/cartoes", label: "Cartões", perm: "financeiro.pagar.ver" },
    { value: "/financeiro/dre", label: "DRE gerencial", perm: "financeiro.relatorios.ver" },
    { value: "/financeiro/fluxo-de-caixa", label: "Fluxo de caixa", perm: "financeiro.relatorios.ver" },
    { value: "/financeiro/orcamento", label: "Orçamento de despesas", perm: "financeiro.orcamento.ver" },
    { value: "/financeiro/boletos", label: "Boletos", perm: "financeiro.boletos.ver" },
    { value: "/financeiro/cheques", label: "Cheques", perm: "financeiro.cheques.ver" },
    { value: "/financeiro/auxiliares", label: "Contas, plano e categorias", perm: "financeiro.auxiliares.ver" },
  ]
    .filter((i) => can(i.perm) || (i.perm === "financeiro.pagar.ver" && can("financeiro.receber.ver")))
    .filter((i) => i.value !== "/financeiro/credito-cliente" || can(VER_CREDITO))
    // em «Contas, plano e categorias» a segunda fileira de abas já leva à conciliação: aqui seria uma aba repetida
    .filter((i) => i.value !== "/financeiro/conciliacao" || !path.startsWith("/financeiro/auxiliares"));
  const atual = items.find((i) => path.startsWith(i.value))?.value ?? items[0]?.value;
  return <Tabs className="reveal fin-tabs" items={items} value={atual} onChange={(v) => nav({ to: v })} />;
}

export const useFinPlano = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["fin-plano"], queryFn: () => api.call(api.client.GET("/financeiro/plano-contas", { params: { query: {} } })), staleTime: 60_000 });
export const useFinContas = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["fin-contas"], queryFn: () => api.call(api.client.GET("/financeiro/contas-bancarias", { params: { query: {} } })), staleTime: 60_000 });
export const useFinFormas = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["fin-formas"], queryFn: () => api.call(api.client.GET("/financeiro/formas-pagamento")), staleTime: 60_000 });
export const useFinSituacoes = () => useQuery({ queryKey: ["fin-situacoes"], queryFn: () => api.call(api.client.GET("/financeiro/situacoes")), staleTime: 60_000 });
export const useFinCategorias = () => useQuery({ queryKey: ["fin-categorias"], queryFn: () => api.call(api.client.GET("/financeiro/categorias-dre")), staleTime: 60_000 });
export const useFinTabelasRateio = (opcoes?: OpcoesAviso) => useQuery({ ...opcoes, queryKey: ["fin-rateios"], queryFn: () => api.call(api.client.GET("/financeiro/tabelas-rateio")), staleTime: 60_000 });

/** UX-45: os nomes dos apoios (a faixa de erro os diz) moraram aqui; agora ficam em `lib/nomes-apoio.ts`, comum a vendas e financeiro. */
export { OQUE };

/** Contas do último nível do plano de contas para o tipo de lançamento. */
export function contasDoPlano(plano: Schemas["FinPlanoConta"][] | undefined, tipo: Tipo) {
  const mov = tipo === "pagar" ? "pagamento" : "recebimento";
  return (plano ?? []).filter((p) => p.nivel === 3 && p.movimentacao === mov && p.ativo);
}

export const STATUS: Record<string, { rotulo: string; cor: string }> = {
  em_aberto: { rotulo: "Em aberto", cor: "roxo" },
  parcial: { rotulo: "Parcial", cor: "amarelo" },
  atrasado: { rotulo: "Atrasado", cor: "vermelho" },
  confirmado: { rotulo: "Confirmado", cor: "verde" },
  cancelado: { rotulo: "Cancelado", cor: "cinza" },
};

export function StatusSelo({ status }: { status: string }) {
  const s = STATUS[status] ?? { rotulo: status, cor: "cinza" };
  return <span className={`status sit-${s.cor}`}>{s.rotulo}</span>;
}

export function errosDe(e: unknown): Record<string, string> {
  return e instanceof ApiError ? errosDeCampos(e) : { _: "Não foi possível concluir." };
}

/**
 * MP-04: a baixa de uma conta que a maquininha está cobrando pede confirmação (409 `cobranca-na-maquininha`). `enviar` repete com a
 * confirmação marcada; sem ela, devolve null e nada é baixado.
 */
export function naMaquininha<T>(confirm: ReturnType<typeof useConfirm>["confirm"], enviar: (confirmado: boolean) => Promise<T>): Promise<T | null> {
  return comConfirmacao(confirm, "cobranca-na-maquininha", "Baixar mesmo assim?", "Baixar mesmo assim", enviar);
}

/** MP-04c: cobrar (maquininha ou link) uma conta com boleto ou Pix em aberto pede confirmação (409 `boleto-pix-em-aberto`). */
export function comBoletoOuPix<T>(confirm: ReturnType<typeof useConfirm>["confirm"], enviar: (confirmado: boolean) => Promise<T>): Promise<T | null> {
  return comConfirmacao(confirm, "boleto-pix-em-aberto", "Cobrar mesmo assim?", "Cobrar mesmo assim", enviar);
}

/** MP-04d: emitir ou mandar Pix para uma conta com link de pagamento ativo pede confirmação (409 `link-pagamento-ativo`). */
export function comLinkAtivo<T>(confirm: ReturnType<typeof useConfirm>["confirm"], verbo: "Emitir" | "Enviar", enviar: (confirmado: boolean) => Promise<T>): Promise<T | null> {
  return comConfirmacao(confirm, "link-pagamento-ativo", `${verbo} mesmo assim?`, `${verbo} mesmo assim`, enviar);
}

async function comConfirmacao<T>(confirm: ReturnType<typeof useConfirm>["confirm"], codigo: string, titulo: string, botao: string, enviar: (confirmado: boolean) => Promise<T>): Promise<T | null> {
  try {
    return await enviar(false);
  } catch (e) {
    if (!(e instanceof ApiError) || !ehProblema(e, codigo)) throw e;
    if (!(await confirm(titulo, e.message, botao, true))) return null;
    return enviar(true);
  }
}

export type EntidadeTipo = "fornecedor" | "cliente" | "transportadora" | "funcionario";
export const ENTIDADES: { value: EntidadeTipo; label: string }[] = [
  { value: "fornecedor", label: "Fornecedor" },
  { value: "cliente", label: "Cliente" },
  { value: "transportadora", label: "Transportadora" },
  { value: "funcionario", label: "Funcionário" },
];

const BUSCA_PESSOA = { fornecedor: buscarFornecedores, cliente: buscarClientesCadastro, transportadora: buscarTransportadoras };

export type EntidadeSel = { id: string; nome: string; tipo: EntidadeTipo };

/** Busca de quem paga ou recebe (cliente, fornecedor, transportadora ou funcionário). */
export function BuscaEntidade({ tipo, onPick }: { tipo: EntidadeTipo; onPick: (e: EntidadeSel) => void }) {
  return (
    <BuscaSelect<{ id: string; nome: string; razao_social?: string; documento_formatado?: string }>
      label={`Buscar ${tipo}`}
      placeholder="Busque por nome, CPF ou CNPJ"
      buscar={(q, sinal) =>
        tipo === "funcionario"
          ? api.call(api.client.GET("/funcionarios", { params: { query: { q, per_page: 8 } }, signal: sinal })).then((r) => r.items.map((f) => ({ id: f.id, nome: f.nome })))
          : BUSCA_PESSOA[tipo](q, sinal)
      }
      recentes={tipo === "cliente" ? RECENTES_CLIENTE : undefined}
      render={(p, q) => <PessoaSugerida nome={p.razao_social || p.nome} documento={p.documento_formatado} q={q} />}
      onPick={(p) => onPick({ id: p.id, nome: p.razao_social || p.nome, tipo })}
    />
  );
}

/** Campo de quem paga ou recebe: mostra a busca e, depois da escolha, o nome com o botão que desfaz (DUP-263). */
export function EntidadeEscolhida({ tipo, escolhida, onPick, onLimpar, rotulo, espalhado }: {
  tipo: EntidadeTipo;
  /** `null` mostra a busca. */
  escolhida: { nome: string } | null;
  onPick: (e: EntidadeSel) => void;
  onLimpar: () => void;
  /** Nome acessível do botão. */
  rotulo: string;
  /** Afasta o botão do nome até a borda do campo. */
  espalhado?: boolean;
}) {
  if (!escolhida) return <BuscaEntidade tipo={tipo} onPick={onPick} />;
  return (
    <div className="chip on" style={espalhado ? { justifyContent: "space-between" } : undefined}>
      {escolhida.nome}
      <button className="icon-btn" aria-label={rotulo} onClick={onLimpar}>
        <X className="ic" />
      </button>
    </div>
  );
}

/** Rótulos da forma de pagamento conforme o sentido do lançamento. */
export const RECEBIDO: Record<Tipo, string> = { pagar: "Pago", receber: "Recebido" };
