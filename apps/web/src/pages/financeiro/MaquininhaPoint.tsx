import { gravar, ler } from "../../lib/armazenamento";
import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { CreditCard } from "@phosphor-icons/react";
import { useQuery, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { useState } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { novoId } from "../../lib/id";
import { api, useCan } from "../../lib/session";
import { Button, Field, Select, useConfirm, useToast } from "../../ui/ui";
import { useModoUI } from "../../shell/modo-ui";
import { comBoletoOuPix } from "./comum";
import { ErroOpcoes } from "../../ui/ErroCarregar";

// MP-04: cobrança do saldo de uma conta a receber na maquininha Point do Mercado Pago. Só aparece com a maquininha ligada (ou com
// cobranças antigas). A baixa não é aqui: a venda aprovada entra na conciliação de cartões, ligada à conta.

type Cobranca = Schemas["MPPointCobranca"];

const SITUACAO: Record<string, { rotulo: string; classe: string }> = {
  criando: { rotulo: "Sem confirmação", classe: "s-wait" },
  aberta: { rotulo: "Na maquininha", classe: "s-info" },
  paga: { rotulo: "Paga na maquininha", classe: "s-ok" },
  conferencia: { rotulo: "Requer conferência", classe: "s-wait" },
  falhou: { rotulo: "Não aprovada", classe: "s-cancel" },
  cancelada: { rotulo: "Cancelada", classe: "s-cancel" },
  expirada: { rotulo: "Expirada", classe: "s-draft" },
  estornada: { rotulo: "Devolvida", classe: "s-cancel" },
};

const VIVAS = ["criando", "aberta", "paga", "conferencia"];
const TERMINAL_KEY = "nitrous.mp.terminal";

const PENDENTES = ["mp-point-pendentes"];

/** Consultar e cancelar (ou descartar) uma cobrança: os mesmos botões na conta e nas pendências. */
function useAcoesPoint(chave: QueryKey, confirmarNoCelular = false) {
  const qc = useQueryClient();
  const perguntar = useModoUI() === "celular" && confirmarNoCelular;
  const { confirm, node: confirmacao } = useConfirm();
  const nomeChave = JSON.stringify(chave);
  const [acaoAtual, setAcaoAtual] = useEstadoDaTela(`fin-mp-point:${nomeChave}:acao`, "");
  const [erro, setErro] = useEstadoDaTela(`fin-mp-point:${nomeChave}:erro`, "");

  const enviarAcao = useAcaoUnicaDaTela(`fin-mp-point:${nomeChave}`, async (nome: string, fn: () => Promise<unknown>) => {
    setAcaoAtual(nome);
    try {
      await fn();
    } finally {
      await Promise.all([chave, PENDENTES].map((k) => qc.invalidateQueries({ queryKey: k })));
      setAcaoAtual("");
    }
  });
  const ocupado = enviarAcao.ocupado ? acaoAtual || "enviando" : "";

  async function rodar(nome: string, fn: () => Promise<unknown>) {
    if (enviarAcao.ocupado) return;
    setErro("");
    try {
      await enviarAcao.executar(nome, fn);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    }
  }
  const consultar = (id: string) => rodar("consultar", () => api.call(api.client.POST("/financeiro/mercado-pago/point/cobrancas/{id}/consultar", { params: { path: { id } } })));
  const cancelar = async (c: Cobranca) => {
    if (enviarAcao.ocupado) return;
    const conferi = c.situacao === "conferencia";
    const ok = await confirm(
      conferi ? "Descartar esta cobrança?" : "Cancelar a cobrança?",
      conferi
        ? "Confirme somente após conferir na maquininha ou no aplicativo do Mercado Pago. Descartada a cobrança, a conta volta a aceitar link e maquininha: se o cliente já pagou, registre o recebimento manualmente para evitar cobrança em duplicidade."
        : `A cobrança de ${brl(c.valor)} será removida da maquininha.`,
      conferi ? "Conferido, descartar" : "Cancelar cobrança",
      true,
      "Voltar",
      perguntar,
    );
    if (!ok) return;
    await rodar("cancelar", () => api.call(api.client.POST("/financeiro/mercado-pago/point/cobrancas/{id}/cancelar", { params: { path: { id: c.id }, query: { conferi } } })));
  };
  return { ocupado, erro, rodar, executar: enviarAcao.executar, setErro, consultar, cancelar, confirm, confirmacao };
}

function BotoesCobranca({ c, acoes }: { c: Cobranca; acoes: ReturnType<typeof useAcoesPoint> }) {
  const can = useCan();
  if (!can("integracoes.mercadopago.cobrar") || !["aberta", "criando", "conferencia"].includes(c.situacao)) return null;
  return (
    <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
      <Button onClick={() => acoes.consultar(c.id)} disabled={!!acoes.ocupado} carregando={acoes.ocupado === "consultar"} data-testid="mp-point-consultar">
        Consultar
      </Button>
      {c.situacao !== "criando" && (
        <Button onClick={() => acoes.cancelar(c)} disabled={!!acoes.ocupado} carregando={acoes.ocupado === "cancelar"} data-testid="mp-point-cancelar">
          {c.situacao === "aberta" ? "Cancelar cobrança" : "Conferido, descartar"}
        </Button>
      )}
    </div>
  );
}

function Situacao({ c }: { c: Cobranca }) {
  return (
    <small>
      Valor <b>{brl(c.valor)}</b> · <span className={`status ${SITUACAO[c.situacao]?.classe ?? ""}`} data-testid="mp-point-situacao">{SITUACAO[c.situacao]?.rotulo ?? c.situacao}</span>
    </small>
  );
}

/** Cobranças que ainda dependem de alguém, inclusive as de conta que já não existe. Sem nenhuma, não aparece. */
export function PendenciasPoint() {
  const can = useCan();
  const dados = useQuery({
    queryKey: PENDENTES,
    queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago/point/pendentes")),
    enabled: can("financeiro.receber.ver"),
    refetchInterval: (q) => (q.state.data?.some((c) => c.situacao === "aberta" || c.situacao === "criando") ? 10_000 : false),
  });
  const acoes = useAcoesPoint(PENDENTES);
  if (dados.isError && !dados.data) return <ErroOpcoes q={dados} oque="as pendências da maquininha" />;
  if (!dados.data?.length) return acoes.confirmacao;
  return (
    <div className="pix-dinamico mp-link" data-testid="mp-point-pendencias">
      <div className="mp-link-cab">
        <b>Maquininha Point: pendências</b>
        <small>Cobranças sem resultado, em conferência, de conta excluída ou já baixada por outro caminho.</small>
      </div>
      {dados.data.map((c) => (
        <div className="pix-info" key={c.id} data-testid="mp-point-pendente">
          <b>
            Conta nº {c.conta_numero}
            {c.conta_descricao ? ` · ${c.conta_descricao}` : ""}
            {c.conta_excluida ? " (excluída)" : ""}
          </b>
          <Situacao c={c} />
          {c.mensagem && <p className="pix-vazio">{c.mensagem}</p>}
          {c.situacao === "paga" && c.conta_excluida && <p className="pix-vazio">Paga, mas a conta foi excluída: confira no Mercado Pago e devolva ou lance o recebimento.</p>}
          {c.conta_baixada_por_fora && <p className="pix-vazio">Paga na maquininha, mas a conta já tem outra baixa: confira e devolva no Mercado Pago ou desfaça a baixa.</p>}
          <BotoesCobranca c={c} acoes={acoes} />
        </div>
      ))}
      {acoes.erro && (
        <p className="pix-vazio" role="alert" data-testid="mp-point-erro">
          {acoes.erro}
        </p>
      )}
      {acoes.confirmacao}
    </div>
  );
}

export function MaquininhaPoint({ lancamentoId, abertura, confirmarNoCelular }: { lancamentoId: string; abertura: number; confirmarNoCelular: boolean }) {
  const can = useCan();
  const perguntar = useModoUI() === "celular" && confirmarNoCelular;
  const toast = useToast();
  const chave = ["mp-point", lancamentoId];
  const dados = useQuery({
    queryKey: chave,
    queryFn: () => api.call(api.client.GET("/financeiro/lancamentos/{id}/mercado-pago/point", { params: { path: { id: lancamentoId } } })),
    // o aviso do Mercado Pago muda o estado no servidor: acompanha o que ainda pode mudar sozinho
    refetchInterval: (q) => {
      const c = q.state.data?.cobrancas?.[0];
      if (c?.situacao === "aberta" || c?.situacao === "criando") return 5000;
      return c?.situacao === "paga" && !c.liberado_em ? 30_000 : false;
    },
  });
  // erro-silencioso: só decide se a falha acima aparece; com a maquininha desligada a tela não mostra nada novo
  const estado = useQuery({ queryKey: ["mp-estado"], queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago")), enabled: can("integracoes.ver"), staleTime: 30_000 });
  const acoes = useAcoesPoint(chave, confirmarNoCelular);
  useReiniciarNaTela(`fin-mp-point:${lancamentoId}:abertura`, [abertura], () => acoes.setErro(""));
  const { ocupado, erro } = acoes;
  const atual: Cobranca | undefined = dados.data?.cobrancas?.[0];
  const viva = !!atual && VIVAS.includes(atual.situacao);
  const podeCobrar = can("integracoes.mercadopago.cobrar");
  const podeEnviar = !!dados.data?.ativo && podeCobrar && Number(dados.data.saldo) > 0 && (!viva || atual?.situacao === "criando");
  const terminais = useQuery({
    queryKey: ["mp-point-terminais"],
    queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago/point/terminais")),
    enabled: podeEnviar && atual?.situacao !== "criando",
    staleTime: 30_000,
  });
  // a maquininha ligada a uma loja só aparece nas contas dela
  const integrados = (terminais.data ?? []).filter((t) => t.integrado && (!t.loja_id || t.loja_id === dados.data?.loja_id));
  const [escolhido, setEscolhido] = useState(() => ler("local", TERMINAL_KEY) ?? "");
  const terminal = integrados.some((t) => t.id === escolhido) ? escolhido : (integrados[0]?.id ?? "");

  if (!dados.data) return estado.data && !estado.data.point_ativo ? null : <ErroOpcoes q={dados} oque="as cobranças na maquininha" />;
  if (!dados.data.ativo && !atual) return null;

  const saldoPoint = dados.data.saldo;
  // cada clique é um pedido; é o servidor que sabe se há cobrança sem confirmação e, nesse caso, repete a mesma (sem cobrar duas vezes)
  const enviar = async () => {
    if (ocupado) return;
    if (
      perguntar &&
      !(await acoes.confirm(
        "Cobrar na maquininha?",
        `Enviar cobrança de ${brl(saldoPoint)} para a maquininha Point agora?`,
        "Enviar à maquininha",
        false,
        "Cancelar",
        true,
      ))
    )
      return;
    acoes.setErro("");
    try {
      const terminalId = atual?.situacao === "criando" ? atual.terminal_id : terminal;
      const chaveIntencao = novoId();
      await comBoletoOuPix(acoes.confirm, async (confirmar) => {
        await acoes.executar("enviar", async () => {
          const r = await api.call(
            api.client.POST("/financeiro/mercado-pago/point/cobrancas", {
              body: { lancamento_id: lancamentoId, terminal_id: terminalId, chave: chaveIntencao, confirmar_boleto_pix_em_aberto: confirmar || undefined },
            }),
          );
          gravar("local", TERMINAL_KEY, terminalId);
          if (r.situacao === "aberta") toast("Cobrança enviada à maquininha.");
          else if (r.situacao === "paga") toast("Pagamento confirmado na maquininha.");
        });
        return true;
      });
    } catch (e) {
      acoes.setErro(msgErro(e, "Não foi possível concluir."));
    }
  };

  return (
    <div className="pix-dinamico mp-link" data-testid="mp-point">
      <div className="mp-link-cab">
        <b>Maquininha Point</b>
        <small>Envia o saldo para o aparelho do Mercado Pago. A baixa ocorre na conciliação de cartões, com a taxa.</small>
      </div>
      {atual && (
        <div className="pix-info">
          <Situacao c={atual} />
          {atual.mensagem && (
            <p className="pix-vazio" data-testid="mp-point-mensagem">
              {atual.mensagem}
            </p>
          )}
          {atual.situacao === "paga" && (
            <small data-testid="mp-point-paga">
              {atual.liberado_em ? "Dinheiro liberado: concilie o repasse em Conciliação de cartões." : "Aguardando o Mercado Pago liberar o dinheiro."} A conta continua em aberto até o repasse ser
              conciliado: não cobre o cliente novamente.
            </small>
          )}
          <BotoesCobranca c={atual} acoes={acoes} />
        </div>
      )}
      {podeEnviar && atual?.situacao !== "criando" && (
        <>
          <ErroOpcoes q={terminais} oque="as maquininhas" />
          {terminais.data && integrados.length === 0 ? (
            <p className="pix-vazio" data-testid="mp-point-sem-terminal">
              {/* quem não liga maquininha a loja continua lendo o texto de sempre */}
              {terminais.data.some((t) => t.loja_id)
                ? "Nenhuma maquininha desta loja no modo integrado. Ative ou vincule à loja em Configurações › Integrações › Mercado Pago."
                : "Nenhuma maquininha no modo integrado. Ative em Configurações › Integrações › Mercado Pago."}
            </p>
          ) : (
            <Field label="Maquininha">
              <Select value={terminal} onChange={(e) => setEscolhido(e.target.value)} options={integrados.map((t) => ({ value: t.id, label: t.id.replace("__", " · ") }))} data-testid="mp-point-terminal" />
            </Field>
          )}
        </>
      )}
      {podeEnviar && (atual?.situacao === "criando" || !!terminal) && (
        <Button className="primary" onClick={enviar} disabled={!!ocupado} carregando={ocupado === "enviar"} data-testid="mp-point-cobrar">
          <CreditCard className="ic" /> {atual?.situacao === "criando" ? "Enviar novamente" : `Cobrar ${brl(dados.data.saldo)} na maquininha`}
        </Button>
      )}
      {erro && (
        <p className="pix-vazio" role="alert" data-testid="mp-point-erro">
          {erro}
        </p>
      )}
      {acoes.confirmacao}
    </div>
  );
}
