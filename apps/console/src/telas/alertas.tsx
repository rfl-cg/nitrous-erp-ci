import { useEffect, useState } from "react";
import { get, post, put, ApiError } from "../api";
import { dataHora } from "../format";
import { Card, Chip, Estado, Icone, Vazio, useCarga, useToast, type Tom } from "../ui";
import type { AlertasPlataforma, ItemDeAlerta, TesteDeAlerta } from "./alertas.tipos";
import { ModalMotivo } from "./motivo";
import "./alertas.css";

const NIVEL: Record<string, Tom> = { critico: "bad", atencao: "warn", info: "info" };
const NOME_NIVEL: Record<string, string> = { critico: "Crítico", atencao: "Atenção", info: "Informação" };

/** Os três quadros de REG-07/CD-43: o que gera alerta, por onde avisar e os alertas recentes. */
export function AlertasQuadros() {
  const c = useCarga(() => get<AlertasPlataforma>("/plataforma/alertas"), [], 120_000);
  return <Estado c={c} linhas={6}>{(d) => <Quadros d={d} recarregar={c.recarregar} />}</Estado>;
}

type Rascunho = { push: boolean; whatsapp: boolean; silencio: boolean; itens: ItemDeAlerta[] };

const doServidor = (d: AlertasPlataforma): Rascunho => ({ push: d.push.ligado, whatsapp: d.whatsapp.ligado, silencio: d.silencio, itens: (d.itens ?? []).map((i) => ({ ...i })) });

type Modal =
  // o que foi conferido ao abrir: uma versão nova que chegue com a janela aberta é recusada (409), não sobrescrita
  | { tipo: "salvar"; versao: number; rascunho: Rascunho }
  | { tipo: "teste" }
  | { tipo: "registrar"; aparelho: Aparelho }
  | { tipo: "remover"; id: string; nome: string };

function Quadros({ d, recarregar }: { d: AlertasPlataforma; recarregar: () => void }) {
  const toast = useToast();
  const [r, setR] = useState(() => doServidor(d));
  // a atualização de fundo não apaga o que está sendo escolhido: só uma versão nova no servidor troca o rascunho
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => setR(doServidor(d)), [d.versao]);
  const [modal, setModal] = useState<Modal | null>(null);
  const [teste, setTeste] = useState<TesteDeAlerta | null>(null);
  const meu = useEsteAparelho(d);
  const [erroAparelho, setErroAparelho] = useState("");
  const mudou = JSON.stringify(r) !== JSON.stringify(doServidor(d));
  const item = (codigo: string, p: Partial<ItemDeAlerta>) => setR((x) => ({ ...x, itens: x.itens.map((i) => (i.codigo === codigo ? { ...i, ...p } : i)) }));
  const aparelhos = d.aparelhos ?? [];
  const registrado = aparelhos.some((a) => a.identificador === meu);
  const recentes = d.recentes ?? [];

  async function prepararRegistro() {
    setErroAparelho("");
    try {
      setModal({ tipo: "registrar", aparelho: await assinarEsteAparelho(d.chave_push ?? "") });
    } catch (e) {
      setErroAparelho(e instanceof Error ? e.message : "Não foi possível registrar este aparelho.");
    }
  }

  return (
    <div className="grid alertas">
      <Card classe="s7" titulo="O que gera alerta" sub="um alerta grave avisa mesmo no horário de silêncio e é o único enviado por WhatsApp">
        {r.itens.map((i) => (
          <div className="row-sw" key={i.codigo} data-item={i.codigo}>
            <div className="mid">
              <b id={`al-${i.codigo}`}>{i.nome}</b>
              <span>{i.descricao}</span>
              {i.codigo === "backup" || i.codigo === "erro_novo" ? <span>Esta opção controla somente o telefone e o WhatsApp. O e-mail segue a opção de alertas imediatos, no quadro «Configuração».</span> : null}
              <label className="grave">
                <input type="checkbox" checked={i.grave} aria-label={`Alerta grave: ${i.nome}`} onChange={(e) => item(i.codigo, { grave: e.target.checked })} />
                Grave
              </label>
            </div>
            <button type="button" className="sw" role="switch" aria-checked={i.ativo} aria-labelledby={`al-${i.codigo}`} onClick={() => item(i.codigo, { ativo: !i.ativo })} />
          </div>
        ))}
      </Card>

      <Card classe="s5" titulo="Por onde avisar">
        <div className="row-sw" data-canal="push">
          <div className="mid">
            <b id="al-push">Notificação no telefone</b>
            <span>{aparelhos.length === 0 ? "Nenhum aparelho registrado" : aparelhos.length === 1 ? "1 aparelho registrado" : `${aparelhos.length} aparelhos registrados`}</span>
            {d.push.motivo ? <span>{d.push.motivo}</span> : null}
          </div>
          <Canal disponivel={d.push.disponivel} ligado={r.push} rotulo="al-push" mudar={(v) => setR((x) => ({ ...x, push: v }))} />
        </div>
        {aparelhos.length > 0 ? (
          <ul className="list aparelhos" aria-label="Aparelhos registrados">
            {aparelhos.map((a) => (
              <li className="li" key={a.id}>
                <div className="mid"><b>{a.nome}{a.identificador === meu ? " (este aparelho)" : ""}</b><span>Registrado em {dataHora(a.criado_em)}</span></div>
                <button type="button" className="btn sm" onClick={() => setModal({ tipo: "remover", id: a.id, nome: a.nome })}>Remover aparelho</button>
              </li>
            ))}
          </ul>
        ) : null}
        {d.push.disponivel && !registrado ? (
          podeReceber() ? <button type="button" className="btn" onClick={() => void prepararRegistro()}>Registrar este aparelho</button> : <p className="note">Este navegador não recebe notificações.</p>
        ) : null}
        {erroAparelho ? <div className="form-err" role="alert">{erroAparelho}</div> : null}
        <p className="note">No iPhone, adicione o console à tela de início para receber.</p>

        <div className="row-sw" data-canal="whatsapp">
          <div className="mid">
            <b id="al-wa">WhatsApp</b>
            <span>Somente alertas graves, no celular confirmado da sua conta</span>
            {d.whatsapp.motivo ? <span>{d.whatsapp.motivo}</span> : null}
          </div>
          <Canal disponivel={d.whatsapp.disponivel} ligado={r.whatsapp} rotulo="al-wa" mudar={(v) => setR((x) => ({ ...x, whatsapp: v }))} />
        </div>
        <div className="row-sw" data-canal="email">
          <div className="mid">
            <b>E-mail</b>
            <span>{d.email.configurado
              ? `Resumo diário ${d.email.resumo_ativo ? `ativado, às ${String(d.email.resumo_hora).padStart(2, "0")}h` : "desativado"}; alertas imediatos ${d.email.alertas ? "ativados" : "desativados"}. Altere no quadro «Configuração».`
              : "O envio de e-mail não está configurado neste ambiente."}</span>
          </div>
        </div>
        <div className="row-sw" data-canal="silencio">
          <div className="mid"><b id="al-sil">Horário de silêncio</b><span>Das {d.silencio_de}h às {d.silencio_ate}h, no telefone e no WhatsApp</span></div>
          <button type="button" className="sw" role="switch" aria-checked={r.silencio} aria-labelledby="al-sil" onClick={() => setR((x) => ({ ...x, silencio: !x.silencio }))} />
        </div>

        <div className="acoes">
          <button type="button" className="btn primary" onClick={() => (mudou ? setModal({ tipo: "salvar", versao: d.versao, rascunho: r }) : toast("Não há alteração para salvar"))}>Salvar alertas</button>
          <button type="button" className="btn" onClick={() => setModal({ tipo: "teste" })}>Enviar alerta de teste</button>
        </div>
        {mudou ? <p className="note" role="status">Há alterações não salvas. O teste usa a configuração salva.</p> : null}
        {teste ? (
          <ul className="list" role="status" aria-label="Resultado do teste">
            {(teste.canais ?? []).map((x) => (
              <li className="li" key={x.canal}>
                <span className={`ico ${x.enviado ? "ok" : "info"}`}><Icone nome={x.enviado ? "check" : "alert"} tam={16} /></span>
                <div className="mid"><b>{x.mensagem}</b></div>
              </li>
            ))}
          </ul>
        ) : null}
      </Card>

      <Card classe="s12" titulo="Alertas recentes" plano>
        {recentes.length === 0 ? (
          <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum alerta recente" texto="Os alertas aparecem aqui quando uma das condições ocorrer." /></div>
        ) : (
          <ul className="list recentes">
            {recentes.map((a, i) => (
              <li className="li" key={i}>
                <span className={`ico ${a.resolvido_em ? "ok" : NIVEL[a.nivel] ?? ""}`}><Icone nome={a.resolvido_em ? "check" : "alert"} tam={16} /></span>
                <div className="mid">
                  <b>{a.titulo}</b>
                  {a.detalhe ? <span className="det">{a.detalhe}</span> : null}
                  <span className="det">{dataHora(a.quando)}{a.resolvido_em ? ` · encerrado em ${dataHora(a.resolvido_em)}` : ""}</span>
                </div>
                <Chip tom={a.resolvido_em ? "ok" : NIVEL[a.nivel]}>{a.resolvido_em ? "Encerrado" : NOME_NIVEL[a.nivel]}</Chip>
                <div className="links">
                  {a.destino ? <a className="btn sm" href={a.destino}>{rotuloDoDestino(a.destino)}</a> : null}
                  {a.issue_url ? <a className="btn sm" href={a.issue_url} target="_blank" rel="noreferrer">Abrir issue no GitHub</a> : null}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Card>

      {modal?.tipo === "salvar" ? (
        <ModalMotivo id="m-al" titulo="Salvar alertas" botao="Salvar" fechar={() => setModal(null)}
          aoConfirmar={async (motivo) => {
            try {
              const x = modal.rascunho;
              await put("/plataforma/alertas", { versao: modal.versao, push: x.push, whatsapp: x.whatsapp, silencio: x.silencio, itens: x.itens.map((i) => ({ codigo: i.codigo, ativo: i.ativo, grave: i.grave })), motivo });
            } catch (e) {
              // outra janela salvou antes: a tela volta ao que está no servidor e a mensagem explica
              if (e instanceof ApiError && e.status === 409) recarregar();
              throw e;
            }
            toast("Alertas salvos");
            setModal(null);
            recarregar();
          }} />
      ) : null}
      {modal?.tipo === "teste" ? (
        <ModalMotivo id="m-al-t" titulo="Enviar alerta de teste" botao="Enviar teste" fechar={() => setModal(null)} texto="O teste sai somente pelos canais ligados."
          aoConfirmar={async (motivo) => {
            setTeste(await post<TesteDeAlerta>("/plataforma/alertas/teste", { motivo }));
            setModal(null);
          }} />
      ) : null}
      {modal?.tipo === "registrar" ? (
        <ModalMotivo id="m-al-r" titulo="Registrar este aparelho" botao="Registrar aparelho" fechar={() => setModal(null)}
          aoConfirmar={async (motivo) => {
            await post("/plataforma/alertas/aparelhos", { ...modal.aparelho, motivo });
            toast("Aparelho registrado");
            setModal(null);
            recarregar();
          }} />
      ) : null}
      {modal?.tipo === "remover" ? (
        <ModalMotivo id="m-al-x" titulo="Remover aparelho" botao="Remover aparelho" perigo texto={`${modal.nome} deixa de receber as notificações.`} fechar={() => setModal(null)}
          aoConfirmar={async (motivo) => {
            await post(`/plataforma/alertas/aparelhos/${modal.id}/remover`, { motivo });
            toast("Aparelho removido");
            setModal(null);
            recarregar();
          }} />
      ) : null}
    </div>
  );
}

/** Canal indisponível não mostra chave para ligar; se já estava ligado, a chave fica para desligar. */
function Canal({ disponivel, ligado, rotulo, mudar }: { disponivel: boolean; ligado: boolean; rotulo: string; mudar: (v: boolean) => void }) {
  if (!disponivel && !ligado) return <Chip apagado>Indisponível</Chip>;
  return <button type="button" className="sw" role="switch" aria-checked={ligado} aria-labelledby={rotulo} onClick={() => mudar(!ligado)} />;
}

const DESTINOS: Record<string, string> = {
  "#logs": "Abrir registros", "#banco": "Abrir banco e backups", "#erros": "Abrir erros", "#filas": "Abrir filas",
  "#ideias": "Abrir ideias", "#custos": "Abrir custos", "#integracoes": "Abrir integrações", "#seguranca": "Abrir segurança", "#vps": "Abrir servidor", "#fiscal": "Abrir fiscal", "#ia": "Abrir IA",
};
const rotuloDoDestino = (destino: string) => DESTINOS[destino.split("?")[0]] ?? "Abrir tela";

// ---------- este aparelho ----------

type Aparelho = { endpoint: string; p256dh: string; auth: string };

const podeReceber = () => "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;

async function sha256(texto: string): Promise<string> {
  const h = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(texto));
  return Array.from(new Uint8Array(h), (b) => b.toString(16).padStart(2, "0")).join("");
}

/** O identificador da assinatura que este navegador já tem, para marcar «este aparelho» na lista. */
function useEsteAparelho(d: AlertasPlataforma): string {
  const [id, setId] = useState("");
  useEffect(() => {
    if (!podeReceber()) return;
    let vivo = true;
    void navigator.serviceWorker
      .getRegistration("/")
      .then((r) => r?.pushManager.getSubscription())
      .then(async (s) => {
        if (s && vivo) setId(await sha256(s.endpoint));
      })
      .catch(() => {});
    return () => {
      vivo = false;
    };
  }, [d]);
  return id;
}

function paraBytes(base64url: string): Uint8Array<ArrayBuffer> {
  const b = atob(base64url.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(base64url.length / 4) * 4, "="));
  return Uint8Array.from(b, (c) => c.charCodeAt(0));
}

async function assinarEsteAparelho(chave: string): Promise<Aparelho> {
  if ((await Notification.requestPermission()) !== "granted") throw new Error("O navegador não permitiu as notificações. Libere-as nas configurações do site e tente novamente.");
  try {
    await navigator.serviceWorker.register("/sw.js");
    const reg = await navigator.serviceWorker.ready;
    const s = (await reg.pushManager.getSubscription()) ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: paraBytes(chave) }));
    const j = s.toJSON();
    return { endpoint: s.endpoint, p256dh: j.keys?.p256dh ?? "", auth: j.keys?.auth ?? "" };
  } catch {
    throw new Error("Não foi possível registrar este aparelho neste navegador.");
  }
}
