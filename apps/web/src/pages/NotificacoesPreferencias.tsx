import { msgErro } from "../lib/erro";
import "../shell/notificacoes.css";
import "./notificacoes-pagina.css";
import { Lock } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState } from "react";
import { useModoUI } from "../shell/modo-ui";
import { api } from "../lib/session";
import { Select, Spinner, Switch, useToast } from "../ui/ui";
import { PushPreferencias } from "./PushPreferencias";

// CEL-18: no celular o corpo é o mesmo, na moldura com o topo próprio
const MolduraCelular = lazy(() => import("../ui/celular/MolduraCelular"));

const ENTREGAS = [
  { value: "nunca", label: "Nunca" },
  { value: "na_hora", label: "Imediato" },
  { value: "resumo", label: "Resumo diário (08:00)" },
];

/** Preferências por usuário (W-02): o que chega no sino e (NOT-04) por e-mail, por aviso: nunca (padrão), na hora ou resumo diário às 08:00. */
export function NotificacoesPreferencias() {
  const modo = useModoUI();
  const toque = modo !== "desktop";
  const toast = useToast();
  const qc = useQueryClient();
  const { data, isPending, isError, refetch } = useQuery({ queryKey: ["notificacoes", "preferencias"], queryFn: () => api.call(api.client.GET("/notificacoes/preferencias")) });
  const [sino, setSino] = useState<Record<string, boolean>>({});
  const [email, setEmail] = useState<Record<string, string>>({});
  const [zap, setZap] = useState<Record<string, boolean>>({});
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (data) {
      setSino(Object.fromEntries(data.avisos.map((a) => [a.chave, a.sino])));
      setEmail(Object.fromEntries(data.avisos.map((a) => [a.chave, a.email])));
      setZap(Object.fromEntries(data.avisos.map((a) => [a.chave, a.whatsapp])));
    }
  }, [data]);

  const mudou = (data?.avisos ?? []).some((a) => (sino[a.chave] ?? a.sino) !== a.sino || (email[a.chave] ?? a.email) !== a.email || (zap[a.chave] ?? a.whatsapp) !== a.whatsapp);
  const todosEm = (v: string) => setEmail(Object.fromEntries((data?.avisos ?? []).map((a) => [a.chave, v])));
  const aplicar = async (fn: () => Promise<unknown>, ok: string) => {
    setErro("");
    setSalvando(true);
    try {
      await fn();
      await qc.invalidateQueries({ queryKey: ["notificacoes"] });
      toast(ok);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setSalvando(false);
    }
  };
  const salvar = () => aplicar(() => api.call(api.client.PUT("/notificacoes/preferencias", { body: { avisos: (data?.avisos ?? []).map((a) => ({ aviso: a.chave, sino: a.critico || (sino[a.chave] ?? a.sino), email: (email[a.chave] ?? a.email) as "nunca" | "na_hora" | "resumo", whatsapp: a.whatsapp_disponivel ? (zap[a.chave] ?? a.whatsapp) : undefined })) } })), "Preferências salvas.");
  const restaurar = () => aplicar(() => api.call(api.client.DELETE("/notificacoes/preferencias")), "Padrão restaurado: cada aviso volta à configuração original.");

  const grupos: { nome: string; itens: NonNullable<typeof data>["avisos"] }[] = [];
  for (const a of data?.avisos ?? []) {
    if (grupos.at(-1)?.nome === a.grupo) grupos.at(-1)!.itens.push(a);
    else grupos.push({ nome: a.grupo, itens: [a] });
  }

  const corpo = (
    <>
      <p className="muted notif-intro">Cada pessoa configura os próprios avisos. São exibidos apenas os tipos liberados pela sua permissão (ex.: Fiscal exige acesso ao módulo Fiscal).</p>
      {erro && (
        <div className="notif-erro" role="alert">
          {erro}
        </div>
      )}
      {isPending && <Spinner />}
      {isError && (
        <div className="notif-estado" role="alert">
          <b>Não foi possível carregar as preferências.</b>
          <button type="button" className="btn" onClick={() => refetch()}>
            Tentar novamente
          </button>
        </div>
      )}
      {data && (
        <>
          <section className="notif-card notif-email" aria-label="Entrega por e-mail">
            <div>
              <b>Entrega por e-mail</b>
              <small>
                Defina, em cada aviso, se ele também é enviado por e-mail: imediatamente ou em um resumo diário às 08:00 (Brasília) com os avisos não lidos do dia anterior. Por padrão, nenhum e-mail é enviado. É enviado apenas ao endereço confirmado da sua conta.
              </small>
            </div>
            <div className="notif-email-acoes">
              <button type="button" className="btn" onClick={() => todosEm("resumo")} disabled={salvando} data-testid="pref-tudo-resumo">
                Tudo no resumo diário
              </button>
              <button type="button" className="btn ghost" onClick={() => todosEm("nunca")} disabled={salvando} data-testid="pref-nenhum-email">
                Nenhum por e-mail
              </button>
            </div>
          </section>
          <PushPreferencias />
          {grupos.map((g) => (
            <section key={g.nome} className="notif-card" aria-label={g.nome}>
              <h2 className="notif-grupo-prefs">{g.nome}</h2>
              {g.itens.map((a) => (
                <div key={a.chave} className="notif-pref" data-testid={`pref-${a.chave}`}>
                  <div className="notif-pref-t">
                    <b>{a.nome}</b>
                    <small>{a.descricao}</small>
                    {a.whatsapp_disponivel && !a.whatsapp_sem_canal && <small>No WhatsApp, apenas o título do aviso é enviado ao seu celular confirmado (Minha conta).</small>}
                    {a.whatsapp_disponivel && a.whatsapp_sem_canal && <small data-testid={`pref-zap-sem-canal-${a.chave}`}>WhatsApp indisponível: a empresa não tem o canal ativado (Configurações › Canais de mensagem). A sua preferência é mantida.</small>}
                    {a.critico && (
                      <small className="notif-critico">
                        <Lock className="ic s" /> Aviso crítico: o sino não pode ser desativado
                      </small>
                    )}
                  </div>
                  <div className="notif-pref-cs">
                    <div className="notif-pref-c">
                      <span>No ERP (sino)</span>
                      {a.critico ? (
                        <span className="switch-trava" title="Aviso crítico: sempre ativado">
                          <Switch checked onChange={() => undefined} label={`${a.nome}: no ERP (sino), sempre ativado`} />
                        </span>
                      ) : (
                        <Switch checked={sino[a.chave] ?? a.sino} onChange={(v) => setSino((s) => ({ ...s, [a.chave]: v }))} label={`${a.nome}: no ERP (sino)`} />
                      )}
                    </div>
                    <div className="notif-pref-c">
                      <span>Por e-mail</span>
                      <Select options={ENTREGAS} value={email[a.chave] ?? a.email} onChange={(e) => setEmail((m) => ({ ...m, [a.chave]: e.target.value }))} aria-label={`${a.nome}: por e-mail`} data-testid={`pref-email-${a.chave}`} />
                    </div>
                    {a.whatsapp_disponivel && (
                      <div className="notif-pref-c" data-testid={`pref-zap-${a.chave}`}>
                        <span>No WhatsApp</span>
                        <Switch checked={zap[a.chave] ?? a.whatsapp} disabled={a.whatsapp_sem_canal} onChange={(v) => setZap((z) => ({ ...z, [a.chave]: v }))} label={`${a.nome}: no WhatsApp`} />
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </section>
          ))}
          <div className="notif-acoes">
            <button type="button" className="btn ghost" onClick={restaurar} disabled={salvando} data-testid="pref-restaurar">
              Restaurar padrão
            </button>
            <button type="button" className="btn primary" onClick={salvar} disabled={salvando || !mudou} data-testid="pref-salvar">
              Salvar preferências
            </button>
          </div>
        </>
      )}
    </>
  );
  if (modo === "celular")
    return (
      <Suspense fallback={<Spinner />}>
        <MolduraCelular nome="notificacoes-preferencias" titulo="Preferências de notificações" classe="notif-pagina notif-prefs">
          {corpo}
        </MolduraCelular>
      </Suspense>
    );
  return (
    <div className="notif-pagina notif-prefs">
      <div className="page-head reveal" data-m14={toque ? "" : undefined}>
        <div>
          <div className="eyebrow">
            <Link to={"/notificacoes" as never}>Notificações</Link> › Preferências
          </div>
          <h1>Preferências de notificações</h1>
        </div>
      </div>
      {corpo}
    </div>
  );
}
