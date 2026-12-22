import { ehSemPermissao, msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { Copy, Link as LinkIcon } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { QR } from "../../ui/QR";
import { ConectarNaCentral } from "../integracoes/ConectarNaCentral";
import { Button, useToast } from "../../ui/ui";
import { ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { useCopiar } from "../../ui/useCopiar";
import { MaquininhaPoint } from "./MaquininhaPoint";

// MP-01: link de pagamento do Mercado Pago (Pix e cartão, em página hospedada por eles) para uma conta a receber. O cliente paga lá;
// o Nitrous nunca recebe dado de cartão. O pagamento aprovado baixa o recebimento sozinho (aviso do Mercado Pago + consulta).

type Link = Schemas["MPLink"];

const SITUACAO: Record<string, { rotulo: string; classe: string }> = {
  ativa: { rotulo: "Aguardando pagamento", classe: "s-info" },
  paga: { rotulo: "Paga e baixada", classe: "s-ok" },
  conferencia: { rotulo: "Pede conferência", classe: "s-wait" },
  expirada: { rotulo: "Expirada", classe: "s-draft" },
  cancelada: { rotulo: "Cancelada", classe: "s-cancel" },
};


export function LinkMercadoPago({ lancamentoId }: { lancamentoId: string }) {
  return (
    <>
      <LinkPagamento lancamentoId={lancamentoId} />
      <MaquininhaPoint lancamentoId={lancamentoId} />
    </>
  );
}

function LinkPagamento({ lancamentoId }: { lancamentoId: string }) {
  const [copiarComAviso] = useCopiar();
  const can = useCan();
  const toast = useToast();
  const copiar = (texto: string, ok: string) => copiarComAviso(texto, { ok, falha: "Não consegui copiar. Selecione o link e copie com Ctrl+C." });
  const qc = useQueryClient();
  const [ocupado, setOcupado] = useState("");
  const emAndamento = useRef(false); // trava síncrona: dois cliques seguidos não geram dois pedidos
  const [erro, setErro] = useState("");
  const chave = ["mp-links", lancamentoId];
  const links = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET("/financeiro/lancamentos/{id}/mercado-pago", { params: { path: { id: lancamentoId } } })) });
  // erro-silencioso: só o aviso «não está conectado»; sem ele o «Gerar link» segue na tela e a API recusa com a mesma orientação, mostrada em mp-link-erro
  const estado = useQuery({ queryKey: ["mp-estado"], queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago")), enabled: can("integracoes.ver"), staleTime: 30_000 });
  const podeCobrar = can("integracoes.mercadopago.cobrar");
  // TD-ERRO-LISTAS-d: sem isto a falha parecia «nenhum link» e oferecia gerar outro por cima do que já existe
  const falhou = estadoDaLista(links, false) === "erro" && !ehSemPermissao(links.error);
  if (!podeCobrar && !links.data?.length && !falhou) return null;
  const atual: Link | undefined = links.data?.find((l) => l.situacao === "ativa") ?? links.data?.[0];
  const naoConectado = estado.data && !estado.data.conectado;

  async function rodar(nome: string, fn: () => Promise<unknown>) {
    if (emAndamento.current) return;
    emAndamento.current = true;
    setOcupado(nome);
    setErro("");
    try {
      await fn();
      await qc.invalidateQueries({ queryKey: chave });
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    } finally {
      emAndamento.current = false;
      setOcupado("");
    }
  }
  const gerar = () => rodar("gerar", () => api.call(api.client.POST("/financeiro/mercado-pago/links", { body: { lancamento_id: lancamentoId } })));
  const consultar = (l: Link) =>
    rodar("consultar", async () => {
      const r = await api.call(api.client.POST("/financeiro/mercado-pago/links/{id}/consultar", { params: { path: { id: l.id } } }));
      toast(r.situacao === "paga" ? "Pagamento confirmado e baixado no recebimento" : r.situacao === "conferencia" ? "O pagamento pede conferência" : "O Mercado Pago ainda não confirmou o pagamento");
      await qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em pages/financeiro/Lancamentos.tsx
    });
  const cancelar = (l: Link) => rodar("cancelar", () => api.call(api.client.POST("/financeiro/mercado-pago/links/{id}/cancelar", { params: { path: { id: l.id } } })));

  return (
    <div className="pix-dinamico mp-link" data-testid="mp-link">
      <div className="mp-link-cab">
        <b>Link de pagamento (Mercado Pago)</b>
        <small>Pix ou cartão na página do Mercado Pago. O cartão nunca passa pelo Nitrous.</small>
      </div>
      {naoConectado && (
        <p className="pix-vazio" data-testid="mp-link-conectar">
          <ConectarNaCentral app="mp" nome="o Mercado Pago" testid="mp-link-conectar-btn">O Mercado Pago não está conectado. </ConectarNaCentral>
        </p>
      )}
      <ErroOpcoes q={links} oque="os links de pagamento" />
      {(!atual || atual.situacao === "expirada" || atual.situacao === "cancelada") && podeCobrar && !naoConectado && !falhou && (
        <Button onClick={gerar} disabled={!!ocupado} carregando={ocupado === "gerar"} data-testid="mp-link-gerar">
          <LinkIcon className="ic" /> Gerar link de pagamento
        </Button>
      )}
      {erro && (
        <p className="pix-vazio" role="alert" data-testid="mp-link-erro">
          {erro}
        </p>
      )}
      {atual && (
        <div className="pix-box">
          {atual.situacao === "ativa" && (
            <div className="pix-qr">
              <QR texto={atual.link} tamanho={160} alt="QR code do link de pagamento" />
            </div>
          )}
          <div className="pix-info">
            <small>
              Valor <b>{brl(atual.valor)}</b> · <span className={`status ${SITUACAO[atual.situacao]?.classe ?? ""}`} data-testid="mp-link-situacao">{SITUACAO[atual.situacao]?.rotulo ?? atual.situacao}</span>
            </small>
            {atual.situacao === "ativa" && <textarea className="pix-code" readOnly value={atual.link} aria-label="Link de pagamento" data-testid="mp-link-url" onFocus={(e) => e.currentTarget.select()} />}
            {atual.mensagem && (
              <p className="pix-vazio" data-testid="mp-link-mensagem">
                {atual.mensagem}
              </p>
            )}
            {atual.taxa && <small>Taxa do Mercado Pago neste pagamento: {brl(atual.taxa)}</small>}
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              {atual.situacao === "ativa" && (
                <button className="btn" onClick={() => copiar(atual.link, "Link copiado.")}>
                  <Copy className="ic" /> Copiar link
                </button>
              )}
              {atual.situacao === "ativa" && can("financeiro.baixar") && (
                <Button onClick={() => consultar(atual)} disabled={!!ocupado} carregando={ocupado === "consultar"} data-testid="mp-link-consultar">
                  Consultar pagamento
                </Button>
              )}
              {atual.situacao === "ativa" && podeCobrar && (
                <Button onClick={() => cancelar(atual)} disabled={!!ocupado} carregando={ocupado === "cancelar"} data-testid="mp-link-cancelar">
                  Cancelar link
                </Button>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
