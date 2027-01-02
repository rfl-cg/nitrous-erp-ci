import "./canais.css";
import { type Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { api, useCan } from "../../lib/session";
import { somar } from "../../ui/celular/grupos";
import { Empty, Tabs, useConfirm } from "../../ui/ui";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { brl, plural } from "../../lib/format";
import { ErroOpcoes, type ConsultaComErro } from "../../ui/ErroCarregar";
import { capitalizar } from "../../lib/datas";
import { OQUE } from "../../lib/nomes-apoio";
import { BotoesPagina } from "../../ui/Paginacao";
import type { OpcoesAviso } from "../../lib/query-client";

// CV-06 e CV-07: telas dos canais de venda (Mercado Livre, Shopee, Nuvemshop, Shopify, Tray, Magalu e Amazon). Tipos, consultas e o cabeçalho com as abas, comuns às telas.

export type Conta = Schemas["ContaCanal"];
export type Anuncio = Schemas["AnuncioCanal"];
export type Pedido = Schemas["PedidoDoCanal"];
export type Atividade = Schemas["AtividadeCanal"];
export type Pergunta = Schemas["PerguntaCanal"];
export type Conversa = Schemas["ConversaCanal"];
export type RespostaRapida = Schemas["RespostaRapida"];
export type PedidoDeDados = Schemas["SolicitacaoPrivacidadeCanal"];

export const NOME_CANAL: Record<string, string> = { ml: "Mercado Livre", shopee: "Shopee", nuvemshop: "Nuvemshop", shopify: "Shopify", tray: "Tray", magalu: "Magalu", amazon: "Amazon" };
export const SIGLA_CANAL: Record<string, string> = { ml: "ML", shopee: "SH", nuvemshop: "NS", shopify: "SY", tray: "TY", magalu: "MG", amazon: "AZ" };

/** Canais que a tela oferece, na ordem em que aparecem (o servidor diz quais estão ligados: /canais/disponiveis). */
export const CANAIS = ["ml", "shopee", "nuvemshop", "shopify", "tray", "magalu", "amazon"] as const;
/** Canais que só ligam com o aplicativo do Nitrous registrado no servidor: desligados, dizem «Aguardando credenciais». */
export const AGUARDA_CREDENCIAIS = ["magalu", "amazon"];
/** «no Mercado Livre», «no Magalu»; os demais, «na». */
export const emCanal = (canal: string) => `${canal === "ml" || canal === "magalu" ? "no" : "na"} ${NOME_CANAL[canal] ?? canal}`;
/** Dicas das configurações que mudam de canal para canal (sem a do canal, vale a do Mercado Livre). */
export const DICA_PAUSAR_ZERO: Record<string, string> = {
  ml: "O Mercado Livre já pausa automaticamente e reativa quando há saldo.",
  shopee: "A Shopee retira o produto da venda automaticamente quando o estoque zera.",
  nuvemshop: "A Nuvemshop exibe «sem estoque» automaticamente quando o saldo da variação zera.",
  shopify: "A Shopify exibe «esgotado» automaticamente quando o saldo da variação zera.",
  tray: "A Tray retira o produto da venda ou exibe «indisponível» automaticamente quando o estoque zera, conforme a regra de estoque esgotado da loja.",
  magalu: "No Magalu o SKU com saldo zero deixa de ser vendido; o Nitrous envia o saldo e o Magalu faz o resto.",
  amazon: "Na Amazon o anúncio com saldo zero deixa de ser comprável; o Nitrous envia o saldo (só do estoque que você despacha) e a Amazon faz o resto.",
};
export const DICA_NFE: Record<string, string> = {
  ml: "O Mercado Livre só libera a etiqueta após a nota.",
  shopee: "A Shopee solicita a nota quando o pedido fica «Aguardando nota fiscal» e só libera o envio após a nota.",
  magalu: "O Magalu recebe o XML da nota na entrega do pedido e só libera o envio após a nota.",
  amazon: "A Amazon recebe o XML da nota quando o solicita (pedido «Aguardando nota fiscal» na Seller Central) e só libera o envio após a nota.",
};

/** Canais que são a loja própria do vendedor (Nuvemshop, Shopify, Tray): sem intermediador na NF-e e a nota não volta ao canal. */
export const LOJA_PROPRIA = ["nuvemshop", "shopify", "tray"];

/** Canais que pedem o endereço da loja antes de autorizar (a autorização fica no endereço da própria loja): o texto do campo de cada um. */
export const ENDERECO_LOJA: Record<string, { rotulo: string; dica: string; exemplo: string }> = {
  shopify: { rotulo: "Endereço da loja na Shopify", dica: "O endereço do painel da loja, como minha-loja.myshopify.com (não o domínio da vitrine).", exemplo: "minha-loja.myshopify.com" },
  tray: { rotulo: "Endereço da loja na Tray", dica: "O endereço da sua loja na plataforma da Tray, como minhaloja.commercesuite.com.br. Loja com domínio próprio ainda não é aceita.", exemplo: "minhaloja.commercesuite.com.br" },
};
export const ehLojaPropria = (canal: string) => LOJA_PROPRIA.includes(canal);

export const useContas = (ativo = true) =>
  useQuery({ queryKey: ["canais", "contas"], queryFn: () => api.call(api.client.GET("/canais/contas")), enabled: ativo, refetchInterval: 20_000 });

/** As contas dos canais nunca carregaram (TD-ERRO-LISTAS-e): sem isto a tela dizia «Nenhuma conta conectada». Mesmo texto em toda tela. */
export const ErroContas = ({ q }: { q: ConsultaComErro }) => <ErroOpcoes q={q} oque={OQUE.contasCanais} />;

/** Tamanho da página das listas dos canais (DUP-208): o mesmo em Pedidos, Anúncios, Etiquetas, Repasses e Perguntas. */
export const POR_PAGINA = 25;

/** Rodapé «N–M de T · Anterior · Próxima» das telas dos canais (DUP-208); o `ui/Paginacao` tem outro texto e outra classe. */
export function Paginas({ pagina, total, aoMudar }: { pagina: number; total: number; aoMudar: (p: number) => void }) {
  return (
    <nav className="cv-pag" aria-label="Paginação">
      <span>{total === 0 ? 0 : (pagina - 1) * POR_PAGINA + 1}–{Math.min(pagina * POR_PAGINA, total)} de {total}</span>
      <BotoesPagina pagina={pagina} total={total} tamanho={POR_PAGINA} paginar={aoMudar} botaoClasse="btn sm" />
    </nav>
  );
}

/** Os pedidos de dados de consumidores (LGPD) dos canais: a tela deles e o aviso na aba «Canais». */
export const usePrivacidadeCanais = (ativo: boolean) =>
  useQuery({ queryKey: ["canais", "privacidade"], queryFn: () => api.call(api.client.GET("/canais/privacidade")), enabled: ativo, refetchInterval: 60_000 });

/** Canais que têm conector ligado neste servidor (o aplicativo do Nitrous está configurado). */
export const useCanaisDisponiveis = (opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes, queryKey: ["canais", "disponiveis"], queryFn: () => api.call(api.client.GET("/canais/disponiveis")), staleTime: 5 * 60_000 });

/** Marca do canal (ML, SH). Só decorativa: o nome do canal sempre aparece em texto ao lado. */
export function MarcaCanal({ canal, pequena }: { canal: string; pequena?: boolean }) {
  return <span className={`cv-mk ${canal} ${pequena ? "sm" : ""}`} aria-hidden="true">{SIGLA_CANAL[canal] ?? canal.slice(0, 2).toUpperCase()}</span>;
}

type Tom = "ok" | "wait" | "cancel" | "draft" | "info";
export const Selo = ({ tom, children }: { tom: Tom; children: ReactNode }) => <span className={`status s-${tom}`}>{children}</span>;

export const SITUACAO_CONTA: Record<string, { texto: string; tom: Tom }> = {
  conectada: { texto: "Conectada", tom: "ok" },
  reconectar: { texto: "Reconectar", tom: "cancel" },
  desconectada: { texto: "Desconectada", tom: "draft" },
};

const ABAS = [
  { value: "/canais", label: "Canais conectados", perm: "canais.ver" },
  { value: "/canais/anuncios", label: "Anúncios", perm: "canais.anuncios.ver" },
  { value: "/canais/pedidos", label: "Pedidos dos canais", perm: "canais.pedidos.ver" },
  { value: "/canais/etiquetas", label: "Etiquetas de envio", perm: "canais.pedidos.ver" },
  { value: "/canais/perguntas", label: "Perguntas e mensagens", perm: "canais.perguntas.ver" },
  { value: "/canais/repasses", label: "Tarifas e repasses", perm: "canais.repasses.ver" },
  { value: "/canais/privacidade", label: "Dados de consumidores", perm: "canais.configurar" },
  { value: "/canais/configuracoes", label: "Configurações de canais", perm: "canais.ver" },
];

/** Cabeçalho da página e as abas do módulo. Quem não tem a permissão da tela vê só o aviso, sem consultar nada. */
export function CanaisPagina({ titulo, perm, acoes, children }: { titulo: string; perm: string; acoes?: ReactNode; children: ReactNode }) {
  const can = useCan();
  const nav = useNavigate();
  const { pathname } = useLocation();
  // selo da aba: perguntas esperando resposta e conversas em que a última mensagem é do comprador
  // erro-silencioso: só o número no selo da aba «Perguntas e mensagens»; sem ele a aba abre igual e a caixa tem o erro próprio
  const resumo = useQuery({ queryKey: ["canais", "resumo"], enabled: can("canais.perguntas.ver"), queryFn: () => api.call(api.client.GET("/canais/perguntas/resumo")), refetchInterval: 20_000 });
  const pendentes = resumo.data ? resumo.data.sem_resposta + resumo.data.conversas_aguardando : 0;
  const atual = ABAS.find((a) => a.value === pathname.replace(/\/$/, ""))?.value ?? "/canais";
  return (
    <div className="cv-pg">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas online</div>
          <h1>{titulo}</h1>
        </div>
        {acoes && <div className="actions">{acoes}</div>}
      </div>
      <Tabs className="cv-abas" items={ABAS.filter((a) => can(a.perm)).map((a) => ({ value: a.value, label: a.label, count: a.value === "/canais/perguntas" && pendentes > 0 ? pendentes : undefined }))} value={atual} onChange={(v) => nav({ to: v })} />
      {can(perm) ? children : <Empty title="Sem acesso a esta tela" text={`Solicite ao administrador da empresa a permissão ${perm === "canais.configurar" ? "«Conectar e desconectar contas de canais de venda»" : "de ver os canais de venda"}.`} />}
    </div>
  );
}

/** Texto do status do pedido no canal, como o conector o traduz. */
export const STATUS_CANAL: Record<string, string> = {
  aguardando_pagamento: "Aguardando pagamento", pago: "Pago", pronto_envio: "Pronto para envio", enviado: "Enviado", entregue: "Entregue",
  cancelado: "Cancelado", devolucao: "Devolução", devolvido: "Devolução",
  // status próprios da Shopee (CV-07)
  em_cancelamento: "Cancelamento solicitado", aguardando_nota: "Aguardando nota fiscal",
};
export const rotuloStatus = (s: string) => STATUS_CANAL[s] ?? capitalizar(s.replace(/_/g, " "));

/** A loja própria (Nuvemshop, Shopify, Tray) não recebe a nota pela API: autorizada já é o fim do caminho. */
export const nfeDoPedido = (p: Pedido): { texto: string; tom: Tom } => (ehLojaPropria(p.canal) && p.nfe === "autorizada" ? { texto: "Emitida", tom: "ok" } : NFE[p.nfe]);

export const NFE: Record<Pedido["nfe"], { texto: string; tom: Tom }> = {
  sem_nota: { texto: "A emitir", tom: "draft" },
  em_andamento: { texto: "Emitindo", tom: "wait" },
  autorizada: { texto: "Emitida, pendente de envio ao canal", tom: "info" },
  enviada: { texto: "Enviada ao canal", tom: "ok" },
  erro: { texto: "Falha no envio", tom: "cancel" },
};

/**
 * A pergunta antes de emitir NF-e em lote, a mesma no computador e no celular. A seleção atravessa páginas: o hook guarda o valor de
 * cada pedido já visto e só informa o total quando conhece todos. Desenhe o `node` na tela.
 */
export function useConfirmarEmissaoNfe(itens: readonly Pedido[]) {
  const [brutos] = useEstadoDaTela("pedidos:brutos", () => new Map<string, string>());
  for (const p of itens) brutos.set(p.id, p.bruto);
  const { confirm, node } = useConfirm();
  const confirmar = (sel: readonly string[]) => {
    const total = sel.every((id) => brutos.has(id)) ? `Total dos pedidos: ${brl(somar(sel, (id) => brutos.get(id) ?? 0))}. ` : "";
    return confirm(
      `Emitir NF-e de ${sel.length} ${plural(sel.length, "pedido", "pedidos")}?`,
      `${total}A NF-e autorizada é enviada automaticamente ao canal.`,
      "Emitir NF-e",
      false,
      "Cancelar",
      true, // a nota vale de verdade: o botão espera o toque assentar
    );
  };
  return { confirmar, node };
}

/** A pergunta antes de excluir uma resposta rápida, a mesma no computador e no celular. Desenhe o `node` na tela. */
export function useConfirmarExclusaoDeRapida() {
  const { confirm, node } = useConfirm();
  const confirmar = (r: RespostaRapida) => confirm("Excluir resposta rápida?", `«${r.titulo}» deixa de aparecer nos botões de resposta.`, "Excluir resposta", true, "Cancelar", true);
  return { confirmar, node };
}
