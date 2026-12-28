import { PaperPlaneTilt } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { msgErro } from "../lib/erro";
import { linkWeb } from "../lib/links";
import { telegram } from "../lib/telegram";
import { Aviso } from "../ui/DuasEtapasPartes";
import { Button, Spinner, Switch, useToast } from "../ui/ui";

const rotulos: Record<string, string> = {
  fiscal: "Fiscal",
  estoque: "Estoque",
  financeiro: "Financeiro",
  compras: "Compras",
  vendas: "Vendas",
  sistema: "Sistema e aprovações",
  agenda: "Agenda",
};

/**
 * «Conectar Telegram» (Minha conta): gera um link de uso único (t.me/<bot>?start=<código>), espera a pessoa tocar em Iniciar no Telegram e
 * então mostra as preferências do espelho do sino. A empresa liga o canal em Configurações › Canais de mensagem.
 */
export function TelegramCartao() {
  const toast = useToast();
  const qc = useQueryClient();
  const [link, setLink] = useState<{ link: string; bot: string; expira_em: string } | null>(null);
  // erro-silencioso: cartão opcional (o Telegram pode nem estar ligado na empresa); sem resposta ele não aparece
  const estado = useQuery({
    queryKey: ["telegram-estado"],
    queryFn: telegram.estado,
    retry: false,
    refetchInterval: (q) => (link && !q.state.data?.conectado ? 3000 : false),
  });
  const e = estado.data;
  useEffect(() => {
    if (e?.conectado && link) setLink(null);
  }, [e?.conectado, link]);
  const atualizar = () => qc.invalidateQueries({ queryKey: ["telegram-estado"] });
  const conectar = useMutation({
    mutationFn: telegram.conectar,
    onSuccess: (r) => setLink(r),
    onError: (x) => toast(msgErro(x, "Não foi possível gerar o link agora.")),
  });
  const desconectar = useMutation({
    mutationFn: telegram.desconectar,
    onSuccess: () => {
      setLink(null);
      atualizar();
      toast("Telegram desconectado");
    },
    onError: (x) => toast(msgErro(x, "Não foi possível desconectar agora.")),
  });
  const salvar = useMutation({
    mutationFn: (v: { espelhar: boolean; categorias: { categoria: string; ativo: boolean }[] }) => telegram.preferencias(v.espelhar, v.categorias),
    onSuccess: atualizar,
    onError: (x) => toast(msgErro(x, "Não foi possível salvar a seleção no momento.")),
  });

  if (estado.isLoading) return <div className="dfa-status" data-testid="telegram-cartao"><Spinner /></div>;
  if (!e) return null;
  return (
    <div className="dfa-status" data-testid="telegram-cartao" style={{ flexWrap: "wrap" }}>
      <span className="wi"><PaperPlaneTilt className="ic lg" /></span>
      <div style={{ flex: 1, minWidth: 220 }}>
        <b>Telegram</b>
        {e.conectado ? (
          <p data-testid="telegram-texto">
            Conectado{e.usuario ? ` como ${e.usuario}` : ""} (chat {e.chat_final}). Pelo Telegram é possível aprovar pedidos pelos botões, conversar com o Assistente e montar orçamentos por texto ou áudio. Os avisos do sino são enviados apenas se ativados abaixo.
          </p>
        ) : e.disponivel ? (
          <p data-testid="telegram-texto">Conecte o seu Telegram para receber avisos e aprovar pedidos pelo celular. O link é válido por poucos minutos e para um único uso.</p>
        ) : (
          <p data-testid="telegram-texto">O Telegram está desativado na sua empresa. O administrador ativa em Configurações › Canais de mensagem.</p>
        )}
      </div>
      {e.conectado ? (
        <Button onClick={() => desconectar.mutate()} carregando={desconectar.isPending} data-testid="telegram-desconectar">Desconectar</Button>
      ) : (
        <Button className="primary" disabled={!e.disponivel} onClick={() => conectar.mutate()} carregando={conectar.isPending} data-testid="telegram-conectar">Conectar Telegram</Button>
      )}
      {link && !e.conectado && linkWeb(link.link) && (
        <div style={{ flexBasis: "100%", display: "grid", gap: 8 }} data-testid="telegram-link-bloco">
          <Aviso>
            Abra o link no celular (ou no Telegram do computador) e toque em Iniciar. Ele é válido por 15 minutos e para um único uso.
          </Aviso>
          <a className="btn" href={linkWeb(link.link)} target="_blank" rel="noreferrer" data-testid="telegram-link">Abrir {link.bot} no Telegram</a>
        </div>
      )}
      {e.conectado && (
        <div style={{ flexBasis: "100%", display: "grid", gap: 8 }} data-testid="telegram-preferencias">
          <label style={{ display: "flex", alignItems: "center", gap: 10, minHeight: 44 }}>
            <Switch checked={e.espelhar} label="Espelhar os avisos do sino no Telegram" onChange={(v) => salvar.mutate({ espelhar: v, categorias: [] })} />
            <span>Receber avisos do sino no Telegram</span>
          </label>
          <p className="muted" data-testid="telegram-aviso-privacidade" style={{ margin: 0 }}>
            Desativado por padrão. O texto dos avisos (títulos e valores) passa pelos servidores do Telegram: ative apenas as categorias que deseja enviar.
          </p>
          {e.espelhar && (
            <div style={{ display: "grid", gap: 4 }}>
              {e.categorias.map((c) => (
                <label key={c.categoria} style={{ display: "flex", alignItems: "center", gap: 10, minHeight: 44 }}>
                  <Switch checked={c.ativo} label={`Espelhar ${rotulos[c.categoria] ?? c.categoria}`} onChange={(v) => salvar.mutate({ espelhar: true, categorias: [{ categoria: c.categoria, ativo: v }] })} />
                  <span>{rotulos[c.categoria] ?? c.categoria}</span>
                </label>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
