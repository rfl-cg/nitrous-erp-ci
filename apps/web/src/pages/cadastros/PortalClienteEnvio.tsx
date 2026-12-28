import { msgErroSimples } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { Check, Info, Link as LinkIcon, PaperPlaneTilt } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { copiarTexto } from "../../lib/copiar";
import { dataBR, dataHoraBR, contagem } from "../../lib/format";
import { telefoneDe } from "../../lib/pessoa";
import { api, useCan } from "../../lib/session";
import { Modal, useConfirm, useToast } from "../../ui/ui";
import "../portal-cliente.css";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";

type Link = Schemas["LinkPortal"];
type Canal = "email" | "whatsapp" | "manual";

const ROTULO_CANAL: Record<string, string> = { email: "E-mail", whatsapp: "WhatsApp", manual: "Link copiado" };
const CHIP: Record<string, { cls: string; txt: string }> = {
  ativo: { cls: "ok", txt: "Ativo" },
  expirado: { cls: "mute", txt: "Expirado" },
  revogado: { cls: "bad", txt: "Revogado" },
};

const msgErro = (e: unknown) => msgErroSimples(e, "Não foi possível concluir.");

/** Botão «Enviar portal ao cliente» + diálogo (CLI-01). Serve a ficha do cliente e a linha do título em atraso na cobrança. */
export function EnviarPortalCliente({ clienteId, nome, lancamentoId, className = "btn" }: { clienteId: string; nome: string; lancamentoId?: string; className?: string }) {
  const can = useCan();
  const [aberto, setAberto] = useState(false);
  if (!can("cadastros.clientes.editar") && !can("financeiro.receber.editar")) return null;
  return (
    <>
      <button className={className} onClick={() => setAberto(true)} data-testid="portal-enviar">
        <LinkIcon className="ic" />
        Enviar portal ao cliente
      </button>
      {aberto && <DialogoPortal clienteId={clienteId} nome={nome} lancamentoId={lancamentoId} onClose={() => setAberto(false)} />}
    </>
  );
}

export function DialogoPortal({ clienteId, nome, lancamentoId, onClose }: { clienteId: string; nome: string; lancamentoId?: string; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const cli = useQuery({ queryKey: ["clientes", "item", clienteId], queryFn: () => api.call(api.client.GET("/clientes/{id}", { params: { path: { id: clienteId } } })) });
  const chave = ["portal-links", clienteId];
  const links = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET("/clientes/{id}/portal", { params: { path: { id: clienteId } } })) });
  const email = cli.data?.email ?? "";
  const fone = cli.data ? telefoneDe(cli.data) : "";
  const [canal, setCanal] = useState<Canal | "">("");
  const escolhido: Canal = canal || (email ? "email" : fone ? "whatsapp" : "manual");
  const [dias, setDias] = useState("30");
  const [revogar, setRevogar] = useState(true);
  const [enviando, setEnviando] = useState(false);
  const [feito, setFeito] = useState<{ canal: Canal; url?: string } | null>(null);
  const recarregar = () => qc.invalidateQueries({ queryKey: chave });

  const enviar = async () => {
    setEnviando(true);
    try {
      const r = await api.call(
        api.client.POST("/clientes/{id}/portal", { params: { path: { id: clienteId } }, body: { canal: escolhido, validade_dias: Number(dias) as 7 | 30 | 90, revogar_anteriores: revogar, lancamento_id: lancamentoId } }),
      );
      setFeito({ canal: escolhido, url: r.url });
      await recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setEnviando(false);
    }
  };
  const copiar = async (url: string) => {
    if (await copiarTexto(url)) toast("Link copiado.");
    else toast("Não foi possível copiar. Tente novamente.", "erro");
  };
  const revogarUm = async (l: Link) => {
    try {
      await api.call(api.client.DELETE("/clientes/{id}/portal/{link_id}", { params: { path: { id: clienteId, link_id: l.id } } }));
      toast("Link revogado.");
      await recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const revogarTodos = async () => {
    if (!(await confirm("Revogar todos os links?", "Os links ativos deste cliente deixam de funcionar imediatamente. Deseja continuar?", "Revogar todos", true))) return;
    try {
      const r = await api.call(api.client.DELETE("/clientes/{id}/portal", { params: { path: { id: clienteId } } }));
      toast(r.revogados ? `${contagem(r.revogados, "link revogado", "links revogados")}.` : "Não havia link ativo.");
      await recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const ativos = (links.data ?? []).filter((l) => l.situacao === "ativo").length;
  const opcao = (v: Canal, titulo: string, sub: string, off = false) => (
    <label className={off ? "off" : ""}>
      <input type="radio" name="canal-portal" checked={escolhido === v} disabled={off} onChange={() => setCanal(v)} />
      <span>
        <b>{titulo}</b>
        <small>{sub}</small>
      </span>
    </label>
  );

  return (
    <>
      <Modal
        open
        onClose={onClose}
        title="Enviar portal ao cliente"
        footer={
          <>
            <button className="btn ghost" onClick={onClose}>
              {feito ? "Fechar" : "Cancelar"}
            </button>
            <button className="btn primary" onClick={enviar} disabled={enviando || cli.isLoading} data-testid="portal-confirmar">
              {escolhido === "manual" ? <LinkIcon className="ic" /> : <PaperPlaneTilt className="ic" />}
              {escolhido === "manual" ? "Criar link" : "Enviar portal"}
            </button>
          </>
        }
      >
        <div className="pcl-dlg" data-testid="portal-dialogo">
          <p style={{ margin: 0, color: "var(--text-3)", fontSize: 12.5 }}>{nome}</p>
          {feito && (
            <div className="pcl-ok" role="status" data-testid="portal-feito">
              <Check className="ic" />
              <span>{feito.canal === "manual" ? "Link criado. Ele é exibido apenas agora." : `Link enviado por ${feito.canal === "email" ? "e-mail" : "WhatsApp"}.`}</span>
              {feito.url && (
                <button className="btn sm" onClick={() => copiar(feito.url!)} data-testid="portal-copiar">
                  Copiar link
                </button>
              )}
            </div>
          )}
          <div>
            <span className="pcl-lb">Enviar por</span>
            <div className="pcl-chan">
              {opcao("email", "E-mail", email || "Sem e-mail cadastrado", !email)}
              {opcao("whatsapp", "WhatsApp", fone || "Sem celular cadastrado", !fone)}
              {opcao("manual", "Apenas copiar o link", "A entrega ao cliente é feita por você")}
            </div>
            {/* sem isto a falha parecia «Sem e-mail cadastrado» e só deixava copiar o link (TD-ERRO-LISTAS-e) */}
            <ErroOpcoes q={cli} oque="o e-mail e o celular do cliente" />
            <div className="pcl-hint">O WhatsApp usa o canal da empresa e respeita o consentimento do cliente.</div>
          </div>
          <div>
            <label className="pcl-lb" htmlFor="portal-dias">O link expira em</label>
            <select id="portal-dias" className="mini" style={{ width: "100%" }} value={dias} onChange={(e) => setDias(e.target.value)}>
              <option value="7">7 dias</option>
              <option value="30">30 dias (padrão)</option>
              <option value="90">90 dias</option>
            </select>
          </div>
          <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 32, fontSize: 13.5 }}>
            <input type="checkbox" checked={revogar} onChange={(e) => setRevogar(e.target.checked)} style={{ width: 16, height: 16, accentColor: "var(--accent)" }} />
            Revogar os links ativos deste cliente ao enviar
          </label>
          <div className="pcl-aviso">
            <Info className="ic" />
            <span>O cliente verá apenas os próprios dados: boletos em aberto, notas, pedidos e vales. Nunca custo, margem ou dados de outros clientes.</span>
          </div>
          <div>
            <div className="pcl-lk-h">
              <h4>Links deste cliente</h4>
              {ativos > 0 && (
                <button className="btn sm danger" onClick={revogarTodos} data-testid="portal-revogar-todos">
                  Revogar todos
                </button>
              )}
            </div>
            <AvisoAtualizar q={links} />
            <div className="pcl-lk" data-testid="portal-links">
              {estadoDaLista(links, false) === "erro" && <ErroCarregar q={links} oque="os links deste cliente" />}
              {estadoDaLista(links, (links.data ?? []).length === 0) === "vazio" && <div className="pcl-li"><span className="m">Nenhum link criado ainda.</span></div>}
              {(links.data ?? []).map((l) => (
                <div className={`pcl-li${l.situacao === "ativo" ? "" : " off"}`} key={l.id}>
                  <div className="t">
                    {ROTULO_CANAL[l.canal] ?? l.canal}
                    {l.destino ? ` para ${l.destino}` : ""} <span className={`pt-chip ${CHIP[l.situacao]?.cls ?? "mute"}`}>{CHIP[l.situacao]?.txt ?? l.situacao}</span>
                  </div>
                  <div className="m">
                    Criado em {dataBR(l.criado_em)} por {l.criado_por_nome || "—"} · expira em {dataBR(l.expira_em)} ·{" "}
                    {l.ultimo_acesso_em ? `último acesso ${dataHoraBR(l.ultimo_acesso_em)}` : "nunca acessado"}
                  </div>
                  <button className="btn sm danger" disabled={l.situacao !== "ativo"} onClick={() => revogarUm(l)}>
                    Revogar
                  </button>
                </div>
              ))}
            </div>
          </div>
        </div>
      </Modal>
      {node}
    </>
  );
}
