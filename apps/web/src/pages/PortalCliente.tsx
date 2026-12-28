import { type Schemas } from "@nitrous/api-client";
import { ehStatus } from "../lib/erro";
import { Check, Copy, DownloadSimple, Lock, Printer } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { copiarTexto } from "../lib/copiar";
import { imprimirDocumento } from "../lib/documentos";
import { brl, dataBR } from "../lib/format";
import { fmtData } from "../lib/datas";
import { chamarPublico, clientePublico, linkSemDocumento } from "../lib/publico";
import { ErroCarregar, erroDoDetalhe, estadoDaLista } from "../ui/ErroCarregar";
import { Modal, Spinner } from "../ui/ui";
import { BoletoDocumento } from "./financeiro/boletoComum";
import { dataBRd } from "./financeiro/comum";
import "./portal-cliente.css";

type Visao = Schemas["PortalVisao"];
type Boleto = Schemas["PortalBoleto"];

const CHIP_NOTA: Record<string, string> = { autorizada: "ok", cancelada: "mute" };
const ROTULO_NOTA: Record<string, string> = { autorizada: "Autorizada", cancelada: "Cancelada" };

/** Botão de copiar com o aviso «Copiado» no próprio botão (sem toast: a página pública não tem o provedor de avisos). */
function Copiar({ texto, rotulo = "Copiar" }: { texto: string; rotulo?: string }) {
  const [feito, setFeito] = useState(false);
  const [falhou, setFalhou] = useState(false);
  return (
    <button
      className={`btn sm${feito ? " ok" : ""}`}
      onClick={async () => {
        const ok = await copiarTexto(texto);
        setFalhou(!ok);
        setFeito(ok);
        setTimeout(() => { setFeito(false); setFalhou(false); }, 1400);
      }}
    >
      {feito ? <Check className="ic" /> : <Copy className="ic" />}
      <span role="status" aria-live="polite">{feito ? "Copiado" : falhou ? "Falha ao copiar" : rotulo}</span>
    </button>
  );
}

function NaoEncontrada() {
  return (
    <div className="pt-nf" data-testid="portal-404">
      <div>
        <div className="code">404</div>
        <h1>Página não encontrada</h1>
        <p>O endereço pode estar incorreto ou a página não existe mais.</p>
      </div>
    </div>
  );
}

function BoletoCard({ b, onVer }: { b: Boleto; onVer: (id: string) => void }) {
  return (
    <article className="card pt-bol" data-testid="portal-boleto">
      <div className="bol-h">
        <b className="num">Boleto {b.nosso_numero || b.descricao}</b>
        <span className={`pt-chip ${b.vencido ? "bad" : "warn"}`}>{b.vencido ? "Vencido" : "A vencer"}</span>
        <span className="dt">Vencimento {dataBRd(b.vencimento)}</span>
        <span className="val">{brl(b.valor)}</span>
      </div>
      {b.linha_digitavel && (
        <div className="cp">
          <span>Linha digitável</span>
          <div className="row">
            <code className="num" title={b.linha_digitavel}>{b.linha_digitavel}</code>
            <Copiar texto={b.linha_digitavel} />
          </div>
        </div>
      )}
      {b.pix_copia_e_cola && (
        <div className="cp">
          <span>Pix copia e cola</span>
          <div className="row">
            <code title={b.pix_copia_e_cola}>{b.pix_copia_e_cola}</code>
            <Copiar texto={b.pix_copia_e_cola} />
          </div>
        </div>
      )}
      <div className="bol-f">
        <button className="btn primary" onClick={() => onVer(b.id)} data-testid="portal-ver-boleto">
          <DownloadSimple className="ic" />
          Ver 2ª via (imprimir ou salvar em PDF)
        </button>
      </div>
    </article>
  );
}

/** 410 (link expirado ou revogado) e 429 (muitas tentativas): tentar de novo não resolve, segue o aviso de antes. */
const linkEncerrado = (e: unknown) => ehStatus(e, 410, 429);

function SegundaVia({ token, id, onClose }: { token: string; id: string; onClose: () => void }) {
  const det = useQuery({ queryKey: ["portal-boleto", token, id], queryFn: () => chamarPublico(clientePublico.GET("/publico/portal/{token}/boletos/{id}", { params: { path: { token, id } } })) });
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title="2ª via do boleto"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>Fechar</button>
          <button className="btn primary" onClick={() => imprimirDocumento()} disabled={!det.data} data-testid="portal-imprimir">
            <Printer className="ic" />
            Imprimir ou salvar em PDF
          </button>
        </>
      }
    >
      {det.isLoading ? <Spinner /> : det.data ? <BoletoDocumento d={det.data} /> : erroDoDetalhe(det) && !linkEncerrado(det.error) ? <ErroCarregar q={det} oque="o boleto" /> : <p>Não foi possível abrir o boleto.</p>}
    </Modal>
  );
}

function Estado({ children }: { children: string }) {
  return <p className="pt-vazio">{children}</p>;
}

/** Portal do cliente (CLI-01): página pública, sem login. O link é a credencial; só leitura. */
export function PortalCliente({ token }: { token: string }) {
  const q = useQuery({ queryKey: ["portal", token], retry: false, queryFn: () => chamarPublico(clientePublico.GET("/publico/portal/{token}", { params: { path: { token } } })) });
  const [boleto, setBoleto] = useState<string | null>(null);
  if (q.isLoading) return <Spinner />;
  // DUP-89b: o portal não responde 410 (link errado, vencido ou revogado vira o mesmo 404), então 404 segue «Página não encontrada»;
  // rede, 500 e 429 são passageiros e mostram «Tentar de novo».
  if (estadoDaLista(q, false) === "erro" && !linkSemDocumento(q.error)) return <ErroCarregar q={q} oque="o portal" />;
  if (q.error || !q.data) return <NaoEncontrada />;
  const v: Visao = q.data;
  const aberto = v.boletos.reduce((s, b) => s + Number(b.valor), 0);
  const vencidos = v.boletos.filter((b) => b.vencido).length;
  const saldoVales = v.vales.reduce((s, x) => s + Number(x.saldo), 0);
  const tem = (e: string) => v.escopo.includes(e);
  const nBoletos = v.boletos.length;
  return (
    <div className="pt-root" data-testid="portal-cliente">
      <header className="pt-top">
        <div className="in">
          <span className="mark" aria-hidden="true">{(v.empresa[0] ?? "N").toUpperCase()}</span>
          <div className="co">
            {v.empresa}
            <small>Portal do cliente</small>
          </div>
          <div className="exp">
            <Lock className="ic sm" /> Link pessoal e seguro
            <br />
            válido até {fmtData(v.expira_em)}
          </div>
        </div>
      </header>
      <main className="pt">
        <div className="pt-hello">
          <h1>Olá, {v.cliente}</h1>
          <p>Aqui você consulta e baixa seus boletos, notas, pedidos e vales-compra.</p>
        </div>
        <div className="stats">
          {tem("boletos") && (
            <div className={`stat${nBoletos ? " al" : ""}`}>
              <div className="l">Em aberto</div>
              <div className="v">{brl(aberto)}</div>
              <div className="s">{nBoletos ? `${nBoletos} boleto${nBoletos > 1 ? "s" : ""}${vencidos ? ` (${vencidos} vencido${vencidos > 1 ? "s" : ""})` : ""}` : "nenhum boleto pendente"}</div>
            </div>
          )}
          {tem("notas") && (
            <div className="stat">
              <div className="l">Notas fiscais</div>
              <div className="v">{v.notas.length}</div>
              <div className="s">DANFE e XML</div>
            </div>
          )}
          {tem("vales") && (
            <div className="stat">
              <div className="l">Saldo em vales-compra</div>
              <div className="v">{brl(saldoVales)}</div>
              <div className="s">{v.vales.length} vale{v.vales.length === 1 ? "" : "s"} ativo{v.vales.length === 1 ? "" : "s"}</div>
            </div>
          )}
        </div>

        {tem("boletos") && (
          <section className="sec" data-testid="portal-boletos">
            <h2>Boletos em aberto <small>2ª via</small></h2>
            {nBoletos === 0 ? (
              <div className="card pt-empty">
                <span className="bubble"><Check className="ic" /></span>
                <b>Nenhum boleto em aberto</b>
                <p>Nenhum boleto pendente. Os boletos a pagar aparecem nesta lista com a linha digitável, o Pix e a 2ª via.</p>
              </div>
            ) : (
              v.boletos.map((b) => <BoletoCard key={b.id} b={b} onVer={setBoleto} />)
            )}
          </section>
        )}

        {tem("notas") && (
          <section className="sec" data-testid="portal-notas">
            <h2>Notas fiscais <small>mais recentes</small></h2>
            <div className="card">
              {v.notas.length === 0 ? (
                <Estado>Nenhuma nota fiscal ainda.</Estado>
              ) : (
                v.notas.map((n) => (
                  <div className="li" key={n.id}>
                    <div className="top">
                      <b>{n.modelo === 65 ? "NFC-e" : "NF-e"} {n.numero}</b>
                      <span className={`pt-chip ${CHIP_NOTA[n.status] ?? "mute"}`}>{ROTULO_NOTA[n.status] ?? n.status}</span>
                      <span className="r">{brl(n.total)}</span>
                    </div>
                    <div className="meta">Emitida em {fmtData(n.emissao)}</div>
                    <div className="act">
                      <a className="btn sm" href={`/v1/publico/portal/${encodeURIComponent(token)}/notas/${n.id}/danfe/pdf`} download data-testid="portal-danfe">
                        <DownloadSimple className="ic" />DANFE (PDF)
                      </a>
                      {n.pode_baixar && (
                        <a className="btn sm" href={`/v1/publico/portal/${encodeURIComponent(token)}/notas/${n.id}/xml`} download data-testid="portal-xml">
                          <DownloadSimple className="ic" />XML
                        </a>
                      )}
                    </div>
                  </div>
                ))
              )}
            </div>
          </section>
        )}

        {tem("pedidos") && (
          <section className="sec" data-testid="portal-pedidos">
            <h2>Pedidos e orçamentos <small>recentes</small></h2>
            <div className="card">
              {v.pedidos.length === 0 ? (
                <Estado>Nenhum pedido ou orçamento recente.</Estado>
              ) : (
                v.pedidos.map((p) => (
                  <div className="li" key={`${p.etapa}-${p.numero}`}>
                    <div className="top">
                      <b>{p.etapa === "orcamento" ? "Orçamento" : "Pedido"} {p.numero}</b>
                      <span className="r">{p.total ? brl(p.total) : ""}</span>
                    </div>
                    <div className="meta">
                      {p.situacao && <span className="pt-chip info">{p.situacao}</span>}
                      {dataBR(p.data && `${p.data}T12:00:00`, { vazio: "" })}
                    </div>
                    {p.token && (
                      <div className="act">
                        <a className={`btn sm${p.etapa === "orcamento" ? " primary" : ""}`} href={`/p/${encodeURIComponent(p.token)}`} data-testid="portal-pedido">
                          {p.etapa === "orcamento" ? "Ver e responder" : "Ver documento"}
                        </a>
                      </div>
                    )}
                  </div>
                ))
              )}
            </div>
          </section>
        )}

        {tem("vales") && (
          <section className="sec" data-testid="portal-vales">
            <h2>Vales-compra</h2>
            {v.vales.length === 0 ? (
              <div className="card"><Estado>Nenhum vale-compra ativo.</Estado></div>
            ) : (
              v.vales.map((x) => (
                <div className="card vale" key={x.codigo}>
                  <span className={`pt-chip ${x.vencido ? "bad" : "ok"}`}>{x.vencido ? "Vencido" : "Ativo"}</span>
                  <code>{x.codigo}</code>
                  <div className="sd">
                    <b>{brl(x.saldo)}</b>
                    <small>de {brl(x.valor_inicial)}</small>
                    {x.validade && <small data-testid="portal-vale-validade">{x.vencido ? "vencido em" : "válido até"} {dataBRd(x.validade)}</small>}
                  </div>
                </div>
              ))
            )}
          </section>
        )}

        <footer className="pt-foot">
          <span className="ro"><Lock className="ic sm" /> Somente consulta: nenhuma ação nesta página altera o seu cadastro ou os seus pedidos.</span>
          <span>Este link é pessoal. Não encaminhe a outras pessoas.</span>
        </footer>
      </main>
      {boleto && <SegundaVia token={token} id={boleto} onClose={() => setBoleto(null)} />}
    </div>
  );
}
