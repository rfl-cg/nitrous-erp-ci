import { usePodeImprimir } from "../../lib/session";
import { type Schemas } from "@nitrous/api-client";
import { Copy, DownloadSimple, Eye, PaperPlaneTilt } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { copiarTexto } from "../../lib/copiar";
import { msgFixa, msgErro } from "../../lib/erro";
import { abrirBlobEmAba, dataHoraBR, nomeDoCabecalho, salvarArquivo } from "../../lib/format";
import { api } from "../../lib/session";
import { Field, Input, Modal, Switch, useToast } from "../../ui/ui";
import { useModoUI } from "../../shell/modo-ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import type { RotaCompra } from "./Compras";
import { dataBRd } from "./comum";
import { useCustoOculto } from "../../lib/listas-apoio";

const Folha = lazy(() => import("../../ui/celular/Folha").then((m) => ({ default: m.Folha })));

// COM-01: «Enviar ao fornecedor» na gaveta da compra. O PDF e o link de confirmação seguem o padrão da cotação (/cotacao/$token);
// o envio e a abertura ficam registrados em compra_envios. Mesmo padrão de modal da devolução e do recebimento.

type Envio = Schemas["CompraEnvio"];

const ESTADOS: Record<Envio["estado"], { texto: string; cor: string }> = {
  enviado: { texto: "Enviado", cor: "sit-verde" },
  na_fila: { texto: "Na fila", cor: "sit-azul" },
  pendente: { texto: "Enviando", cor: "sit-amarelo" },
  falhou: { texto: "Falhou", cor: "sit-vermelho" },
  bloqueado: { texto: "Bloqueado", cor: "sit-amarelo" },
};

const CANAIS = { email: "E-mail", whatsapp: "WhatsApp" } as const;

function useInvalidarEnvios() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: ["compra-envios"] });
}

/** Baixa o PDF com a sessão e abre numa aba (a rota exige login); se o navegador bloquear a aba, salva o arquivo. */
async function abrirPdf(rota: RotaCompra, id: string, prazo: string) {
  const { blob, response } = await api.callBlob(
    api.client.GET(`/${rota}/{id}/pedido-pdf` as "/compras-produtos/{id}/pedido-pdf", { params: { path: { id }, query: prazo ? { prazo_entrega: prazo } : {} }, parseAs: "blob" }),
  );
  const nome = nomeDoCabecalho(response.headers, "pedido-de-compra.pdf");
  abrirBlobEmAba(blob, { seBloqueada: () => salvarArquivo(blob, nome) });
}

export function EnviarPedidoModal({ compraId, rota, numero, jaEnviado, open, onClose }: { compraId: string; rota: RotaCompra; numero: number; jaEnviado: boolean; open: boolean; onClose: () => void }) {
  const toast = useToast();
  const invalidar = useInvalidarEnvios();
  const podeImp = usePodeImprimir()("estoque.compras");
  const noCelular = useModoUI() === "celular";
  const [porEmail, setPorEmail] = useState(true);
  const [porZap, setPorZap] = useState(false);
  const [email, setEmail] = useState("");
  const [celular, setCelular] = useState("");
  const [prazo, setPrazo] = useState("");
  const [recado, setRecado] = useState("");
  const [comLink, setComLink] = useState(true);
  const [reenviar, setReenviar] = useState(false);
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [res, setRes] = useState<Schemas["ResultadoEnvioPedido"] | null>(null);

  const fechar = () => {
    setRes(null);
    setErro("");
    setReenviar(false);
    onClose();
  };
  const enviar = async () => {
    const canais = [...(porEmail ? ["email"] : []), ...(porZap ? ["whatsapp"] : [])];
    if (canais.length === 0) {
      setErro("Selecione o canal de envio.");
      return;
    }
    setEnviando(true);
    setErro("");
    try {
      const r = await api.call(
        api.client.POST(`/${rota}/{id}/enviar` as "/compras-produtos/{id}/enviar", {
          params: { path: { id: compraId } },
          body: { canais, email: email.trim() || undefined, celular: celular.trim() || undefined, com_link: comLink, prazo_entrega: prazo || undefined, mensagem: recado.trim() || undefined, reenviar },
        }),
      );
      setRes(r);
      invalidar();
      if (r.enviados > 0) toast(`Pedido nº ${numero} enviado ao fornecedor`);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível enviar o pedido."));
    } finally {
      setEnviando(false);
    }
  };
  const copiar = async (link: string) => {
    if (await copiarTexto(link)) toast("Link copiado");
    else toast("Não foi possível copiar: selecione o link e copie.", "erro");
  };

  const rodape = res ? (
    <button className="btn primary" onClick={fechar} data-testid="enviar-pedido-fechar">
      Fechar
    </button>
  ) : (
    <>
      <button className="btn ghost" onClick={fechar}>
        Cancelar
      </button>
      {podeImp && (
        <button className="btn" onClick={() => abrirPdf(rota, compraId, prazo).catch((e) => toast(msgFixa(e, "Não foi possível abrir o PDF."), "erro"))} data-testid="ver-pdf-pedido">
          <Eye className="ic" />
          Ver PDF
        </button>
      )}
      <button className="btn primary" onClick={enviar} disabled={enviando} data-testid="confirmar-envio-pedido">
        <PaperPlaneTilt className="ic" />
        {enviando ? "Enviando…" : "Enviar"}
      </button>
    </>
  );

  const titulo = `Enviar ao fornecedor · compra nº ${numero}`;
  const corpo = res ? (
        <div data-testid="enviar-pedido-resultado" style={{ display: "grid", gap: 10 }}>
          {res.enviados > 0 ? (
            <p style={{ margin: 0 }}>
              <b>{res.enviados === 1 ? "1 envio feito." : `${res.enviados} envios feitos.`}</b> O PDF do pedido foi anexado.
            </p>
          ) : (
            <p style={{ margin: 0 }}>{res.envios.some((e) => e.duplicado) ? "Este pedido já havia sido enviado para este destino: nada foi reenviado." : "Nada foi enviado."}</p>
          )}
          {res.avisos.map((a) => (
            <div className="note warn" role="status" key={a}>
              {a}
            </div>
          ))}
          <ul style={{ listStyle: "none", padding: 0, margin: 0, display: "grid", gap: 8 }}>
            {res.envios.map((e) => (
              <li key={e.id} style={{ display: "grid", gap: 4 }}>
                <span>
                  <span className={`status ${ESTADOS[e.estado].cor}`}>{ESTADOS[e.estado].texto}</span> {CANAIS[e.canal]} · {e.destinatario}
                </span>
                {e.link && (
                  <span style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap" }}>
                    <input readOnly value={e.link} onFocus={(ev) => ev.currentTarget.select()} aria-label="Link de confirmação do pedido" style={{ flex: "1 1 220px", minWidth: 0 }} />
                    <button type="button" className="btn" onClick={() => copiar(e.link!)}>
                      <Copy className="ic" />
                      Copiar link
                    </button>
                  </span>
                )}
              </li>
            ))}
          </ul>
        </div>
      ) : (
        <div style={{ display: "grid", gap: 12 }}>
          <fieldset style={{ border: 0, padding: 0, margin: 0, display: "flex", gap: 16, flexWrap: "wrap" }}>
            <legend className="muted" style={{ fontSize: 12.5, padding: 0, marginBottom: 6 }}>
              Enviar por
            </legend>
            <label style={{ display: "inline-flex", gap: 8, alignItems: "center", minHeight: 44 }}>
              <input type="checkbox" checked={porEmail} onChange={(e) => setPorEmail(e.target.checked)} data-testid="canal-email" />
              E-mail (com o PDF)
            </label>
            <label style={{ display: "inline-flex", gap: 8, alignItems: "center", minHeight: 44 }}>
              <input type="checkbox" checked={porZap} onChange={(e) => setPorZap(e.target.checked)} data-testid="canal-whatsapp" />
              WhatsApp (link)
            </label>
          </fieldset>
          {porEmail && (
            <Field label="E-mail do fornecedor" hint="Vazio: usa o e-mail do cadastro do fornecedor.">
              <Input kind="email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} maxLength={200} aria-label="E-mail do fornecedor" />
            </Field>
          )}
          {porZap && (
            <Field label="Celular do fornecedor" hint="Vazio: usa o celular do cadastro. O envio exige o canal ativado e o consentimento do contato.">
              <Input kind="telefone" type="tel" value={celular} onChange={(e) => setCelular(e.target.value)} maxLength={40} aria-label="Celular do fornecedor" />
            </Field>
          )}
          <Field label="Prazo de entrega" hint="Incluído no PDF, no e-mail e na página do fornecedor.">
            <input type="date" value={prazo} onChange={(e) => setPrazo(e.target.value)} aria-label="Prazo de entrega" />
          </Field>
          <Field label="Mensagem ao fornecedor">
            <textarea rows={3} value={recado} onChange={(e) => setRecado(e.target.value)} maxLength={1000} aria-label="Mensagem ao fornecedor" style={{ width: "100%" }} />
          </Field>
          <div style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}>
            <Switch checked={comLink || porZap} onChange={(v) => !porZap && setComLink(v)} label="Incluir link para o fornecedor confirmar" />
            <span>Incluir link para o fornecedor confirmar{porZap ? " (obrigatório no WhatsApp)" : ""}</span>
          </div>
          {jaEnviado && (
            <label style={{ display: "inline-flex", gap: 8, alignItems: "center", minHeight: 44 }}>
              <input type="checkbox" checked={reenviar} onChange={(e) => setReenviar(e.target.checked)} data-testid="reenviar-pedido" />
              Enviar novamente mesmo sem alterações (o link anterior é desativado)
            </label>
          )}
          {erro && (
            <p className="erro-txt" role="alert" data-testid="enviar-pedido-erro">
              {erro}
            </p>
          )}
        </div>
      );

  if (noCelular) {
    return (
      <Suspense fallback={null}>
        <Folha aberta={open} titulo={titulo} onFechar={fechar} rodape={rodape}>
          {corpo}
        </Folha>
      </Suspense>
    );
  }
  return (
    <Modal open={open} onClose={fechar} title={titulo} footer={rodape}>
      {corpo}
    </Modal>
  );
}

export function useEnviosPedido(compraId: string | null, rota: RotaCompra) {
  return useQuery({
    queryKey: ["compra-envios", compraId],
    enabled: !!compraId,
    queryFn: () => api.call(api.client.GET(`/${rota}/{id}/envios` as "/compras-produtos/{id}/envios", { params: { path: { id: compraId! } } })),
  });
}

/** Histórico dos envios do pedido, com a abertura e a confirmação do fornecedor. Não aparece enquanto não houver envio. */
export function EnviosDoPedido({ compraId, rota }: { compraId: string; rota: RotaCompra }) {
  const q = useEnviosPedido(compraId, rota);
  const toast = useToast();
  const custoOculto = useCustoOculto(); // custo-58: o PDF mostra preços
  const lista = q.data ?? [];
  if (q.isError) return <ErroApoio consultas={[[q, "os envios do pedido"]]} />;
  if (lista.length === 0) return null;
  return (
    <div className="sec" data-testid="envios-pedido">
      <h3>Envios ao fornecedor</h3>
      <ul style={{ listStyle: "none", padding: 0, margin: 0, display: "grid", gap: 10 }}>
        {lista.map((e) => (
          <li key={e.id} style={{ display: "grid", gap: 2 }}>
            <span>
              <span className={`status ${ESTADOS[e.estado].cor}`}>{ESTADOS[e.estado].texto}</span> {CANAIS[e.canal]} · {e.destinatario}
              {e.revogado && <span className="muted"> · substituído por um envio mais novo</span>}
            </span>
            <small className="muted">
              {e.enviado_em ? `Enviado em ${dataHoraBR(e.enviado_em)}` : `Registrado em ${dataHoraBR(e.criado_em)}`}
              {e.enviado_por && ` por ${e.enviado_por}`}
              {e.prazo_entrega && ` · prazo ${dataBRd(e.prazo_entrega)}`}
            </small>
            {e.erro && <small className="erro-txt">{e.erro}</small>}
            {e.com_link && (
              <small>
                {e.aberto_em ? `Aberto pelo fornecedor em ${dataHoraBR(e.aberto_em)}${e.aberturas > 1 ? ` (${e.aberturas} vezes)` : ""}` : "Ainda não aberto pelo fornecedor"}
                {e.confirmado_em && ` · Confirmado em ${dataHoraBR(e.confirmado_em)}${e.previsao_entrega ? `, entrega prevista ${dataBRd(e.previsao_entrega)}` : ""}`}
              </small>
            )}
            {e.confirmacao_obs && <small className="muted">Fornecedor: {e.confirmacao_obs}</small>}
          </li>
        ))}
      </ul>
      {!custoOculto && (
        <button type="button" className="btn ghost" style={{ marginTop: 8 }} onClick={() => abrirPdf(rota, compraId, "").catch((e) => toast(msgFixa(e, "Não foi possível abrir o PDF."), "erro"))}>
          <DownloadSimple className="ic" />
          Ver o PDF do pedido
        </button>
      )}
    </div>
  );
}
