import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { CreditCard } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { brl } from "../../lib/format";
import { novoId } from "../../lib/id";
import { api, useCan } from "../../lib/session";
import { Button, Field, Select, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";

// MP-04: cobrança do saldo de uma conta a receber na maquininha Point do Mercado Pago. Só aparece com a maquininha ligada (ou com
// cobranças antigas). A baixa não é aqui: a venda aprovada entra na conciliação de cartões, ligada à conta.

type Cobranca = Schemas["MPPointCobranca"];

const SITUACAO: Record<string, { rotulo: string; classe: string }> = {
  criando: { rotulo: "Sem confirmação", classe: "s-wait" },
  aberta: { rotulo: "Na maquininha", classe: "s-info" },
  paga: { rotulo: "Paga na maquininha", classe: "s-ok" },
  conferencia: { rotulo: "Pede conferência", classe: "s-wait" },
  falhou: { rotulo: "Não aprovada", classe: "s-cancel" },
  cancelada: { rotulo: "Cancelada", classe: "s-cancel" },
  expirada: { rotulo: "Expirada", classe: "s-draft" },
  estornada: { rotulo: "Devolvida", classe: "s-cancel" },
};

const VIVAS = ["criando", "aberta", "paga", "conferencia"];
const TERMINAL_KEY = "nitrous.mp.terminal";

export function MaquininhaPoint({ lancamentoId }: { lancamentoId: string }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const chave = ["mp-point", lancamentoId];
  const dados = useQuery({
    queryKey: chave,
    queryFn: () => api.call(api.client.GET("/financeiro/lancamentos/{id}/mercado-pago/point", { params: { path: { id: lancamentoId } } })),
    // o aviso do Mercado Pago muda o estado no servidor: acompanha enquanto está na maquininha
    refetchInterval: (q) => (q.state.data?.cobrancas?.[0]?.situacao === "aberta" ? 5000 : false),
  });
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
  const integrados = (terminais.data ?? []).filter((t) => t.integrado);
  const [escolhido, setEscolhido] = useState(() => localStorage.getItem(TERMINAL_KEY) ?? "");
  const terminal = integrados.some((t) => t.id === escolhido) ? escolhido : (integrados[0]?.id ?? "");
  const [ocupado, setOcupado] = useState("");
  const [erro, setErro] = useState("");
  const emAndamento = useRef(false); // trava síncrona: dois cliques seguidos não geram dois pedidos
  const intencao = useRef(""); // a mesma intenção é reenviada com a mesma chave: não cobra duas vezes

  if (!dados.data) return <ErroOpcoes q={dados} oque="as cobranças na maquininha" />;
  if (!dados.data.ativo && !atual) return null;

  async function rodar(nome: string, fn: () => Promise<unknown>) {
    if (emAndamento.current) return;
    emAndamento.current = true;
    setOcupado(nome);
    setErro("");
    try {
      await fn();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    } finally {
      await qc.invalidateQueries({ queryKey: chave });
      emAndamento.current = false;
      setOcupado("");
    }
  }
  const enviar = () =>
    rodar("enviar", async () => {
      intencao.current ||= novoId();
      const terminalId = atual?.situacao === "criando" ? atual.terminal_id : terminal;
      await api.call(api.client.POST("/financeiro/mercado-pago/point/cobrancas", { body: { lancamento_id: lancamentoId, terminal_id: terminalId, chave: intencao.current } }));
      intencao.current = "";
      localStorage.setItem(TERMINAL_KEY, terminalId);
      toast("Cobrança enviada à maquininha.");
    });
  const acao = (nome: "consultar" | "cancelar", id: string) =>
    rodar(nome, async () => {
      if (nome === "consultar") await api.call(api.client.POST("/financeiro/mercado-pago/point/cobrancas/{id}/consultar", { params: { path: { id } } }));
      else await api.call(api.client.POST("/financeiro/mercado-pago/point/cobrancas/{id}/cancelar", { params: { path: { id } } }));
    });

  return (
    <div className="pix-dinamico mp-link" data-testid="mp-point">
      <div className="mp-link-cab">
        <b>Maquininha Point</b>
        <small>Envia o saldo para o aparelho do Mercado Pago. A baixa sai na conciliação de cartões, com a taxa.</small>
      </div>
      {atual && (
        <div className="pix-info">
          <small>
            Valor <b>{brl(atual.valor)}</b> · <span className={`status ${SITUACAO[atual.situacao]?.classe ?? ""}`} data-testid="mp-point-situacao">{SITUACAO[atual.situacao]?.rotulo ?? atual.situacao}</span>
          </small>
          {atual.mensagem && (
            <p className="pix-vazio" data-testid="mp-point-mensagem">
              {atual.mensagem}
            </p>
          )}
          {atual.situacao === "paga" && (
            <small>{atual.liberado_em ? "Dinheiro liberado: concilie o repasse em Conciliação de cartões." : "Aguardando o Mercado Pago liberar o dinheiro."}</small>
          )}
          {podeCobrar && (atual.situacao === "aberta" || atual.situacao === "conferencia") && (
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              {atual.situacao === "aberta" && (
                <Button onClick={() => acao("consultar", atual.id)} disabled={!!ocupado} carregando={ocupado === "consultar"} data-testid="mp-point-consultar">
                  Consultar
                </Button>
              )}
              <Button onClick={() => acao("cancelar", atual.id)} disabled={!!ocupado} carregando={ocupado === "cancelar"} data-testid="mp-point-cancelar">
                {atual.situacao === "aberta" ? "Cancelar cobrança" : "Já conferi, descartar"}
              </Button>
            </div>
          )}
        </div>
      )}
      {podeEnviar && atual?.situacao !== "criando" && (
        <>
          <ErroOpcoes q={terminais} oque="as maquininhas" />
          {terminais.data && integrados.length === 0 ? (
            <p className="pix-vazio" data-testid="mp-point-sem-terminal">
              Nenhuma maquininha no modo integrado. Ative em Configurações › Integrações › Mercado Pago.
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
          <CreditCard className="ic" /> {atual?.situacao === "criando" ? "Enviar de novo" : `Cobrar ${brl(dados.data.saldo)} na maquininha`}
        </Button>
      )}
      {erro && (
        <p className="pix-vazio" role="alert" data-testid="mp-point-erro">
          {erro}
        </p>
      )}
    </div>
  );
}
