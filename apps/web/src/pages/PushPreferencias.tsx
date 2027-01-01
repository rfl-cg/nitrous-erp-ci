// Web Push (LX-12): o consentimento é explícito, por aparelho e por categoria. Nada é pedido sozinho: o navegador só pergunta
// quando a pessoa toca em «Ativar neste aparelho»; as categorias começam todas desligadas.
import { BellRinging, DeviceMobile } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";
import { msgErro } from "../lib/erro";
import { ativarNesteAparelho, assinaturaDeste, desativarNesteAparelho, enviarEscolha, pushSuportado } from "../lib/push";
import { api } from "../lib/session";
import { useModoUI } from "../shell/modo-ui";
import { ErroCarregar } from "../ui/ErroCarregar";
import { Spinner, Switch, useToast } from "../ui/ui";

const KEY = ["notificacoes", "push"] as const;

export function PushPreferencias() {
  const toast = useToast();
  const qc = useQueryClient();
  const consulta = useQuery({ queryKey: KEY, queryFn: () => api.call(api.client.GET("/notificacoes/push")) });
  const { data, isPending, isError } = consulta;
  const celular = useModoUI() === "celular";
  const [aqui, setAqui] = useState<PushSubscription | null | undefined>(undefined); // undefined: ainda olhando
  const [ocupado, setOcupado] = useState(false);
  const suportado = pushSuportado();
  const olhar = useCallback(() => assinaturaDeste().then(setAqui, () => setAqui(null)), []);
  useEffect(() => {
    if (suportado) void olhar();
    else setAqui(null);
  }, [suportado, olhar]);

  const recarregar = () => qc.invalidateQueries({ queryKey: KEY });
  const tentar = async (fn: () => Promise<unknown>, ok: string) => {
    setOcupado(true);
    try {
      await fn();
      await Promise.all([recarregar(), olhar()]);
      if (ok) toast(ok);
    } catch (e) {
      toast(msgErro(e, "Não foi possível alterar o push."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  if (isPending) return <Spinner />;
  // no celular a falha aparece, com nova tentativa, em vez de a seção sumir
  if (isError || !data) return celular ? <ErroCarregar q={consulta} oque="as notificações no aparelho" /> : null;
  const esteAparelho = data.aparelhos.find((a) => a.endpoint === aqui?.endpoint);
  const outros = data.aparelhos.filter((a) => a.endpoint !== aqui?.endpoint);
  const alterna = (chave: string, ligar: boolean) => {
    const atual = esteAparelho?.categorias ?? [];
    const novas = ligar ? [...atual, chave] : atual.filter((c) => c !== chave);
    return tentar(() => enviarEscolha(aqui!, novas), "");
  };

  return (
    <section className="notif-card" aria-label="Notificações no aparelho" data-testid="push-secao">
      <h2 className="notif-grupo-prefs">Notificações no aparelho (push)</h2>
      {!data.ativo ? (
        <div className="notif-pref">
          <div className="notif-pref-t">
            <b>Indisponível neste servidor</b>
            <small>O envio de push ainda não foi configurado (chaves VAPID). O sino e os comunicados continuam disponíveis.</small>
          </div>
        </div>
      ) : !suportado ? (
        <div className="notif-pref">
          <div className="notif-pref-t">
            <b>Este navegador não recebe push</b>
            <small>No iPhone, instale o app na tela de início para receber notificações. Em outros navegadores, atualize para a versão mais recente.</small>
          </div>
        </div>
      ) : (
        <>
          <div className="notif-pref" data-testid="push-este">
            <div className="notif-pref-t">
              <b>
                <DeviceMobile className="ic s" /> Este aparelho
              </b>
              <small>
                {esteAparelho
                  ? "Ativado. Selecione abaixo o que receber aqui, mesmo com o ERP fechado. A tela de bloqueio pode mostrar o título e os primeiros 140 caracteres do aviso."
                  : typeof Notification !== "undefined" && Notification.permission === "denied"
                    ? "As notificações estão bloqueadas neste navegador. Libere-as nas configurações do site e tente novamente."
                    : "Desativado. Ao ativar, o navegador solicita a sua permissão; nada é enviado antes da seleção das categorias. A tela de bloqueio pode mostrar os primeiros 140 caracteres do aviso."}
              </small>
            </div>
            <div className="notif-pref-c">
              {esteAparelho ? (
                <button type="button" className="btn" disabled={ocupado} onClick={() => tentar(desativarNesteAparelho, "Push desativado neste aparelho.")} data-testid="push-desativar">
                  Desativar neste aparelho
                </button>
              ) : (
                <button type="button" className="btn primary" disabled={ocupado || aqui === undefined} onClick={() => tentar(() => ativarNesteAparelho(data.chave_publica ?? "", []), "Ativado. Agora marque as categorias.")} data-testid="push-ativar">
                  <BellRinging className="ic" /> Ativar neste aparelho
                </button>
              )}
            </div>
          </div>
          {esteAparelho &&
            data.categorias.map((c) => (
              <div key={c.chave} className="notif-pref" data-testid={`push-cat-${c.chave}`}>
                <div className="notif-pref-t">
                  <b>{c.nome}</b>
                </div>
                <div className="notif-pref-c">
                  <span>Neste aparelho</span>
                  <Switch checked={esteAparelho.categorias.includes(c.chave)} onChange={(v) => alterna(c.chave, v)} label={`Push de ${c.nome} neste aparelho`} />
                </div>
              </div>
            ))}
          {outros.length > 0 && (
            <>
              <h2 className="notif-grupo-prefs">Outros aparelhos</h2>
              {outros.map((a) => (
                <div key={a.id} className="notif-pref" data-testid="push-outro">
                  <div className="notif-pref-t">
                    <b>{a.rotulo || "Aparelho"}</b>
                    <small>{a.categorias.length ? `Recebe: ${a.categorias.map((k) => data.categorias.find((c) => c.chave === k)?.nome ?? k).join(", ")}` : "Nenhuma categoria ativada"}</small>
                  </div>
                  <div className="notif-pref-c">
                    <button type="button" className="btn ghost" disabled={ocupado} onClick={() => tentar(() => api.call(api.client.DELETE("/notificacoes/push/aparelho", { params: { query: { id: a.id } } })), "Aparelho removido.")} aria-label={`Remover o aparelho ${a.rotulo}`}>
                      Remover
                    </button>
                  </div>
                </div>
              ))}
            </>
          )}
        </>
      )}
    </section>
  );
}
