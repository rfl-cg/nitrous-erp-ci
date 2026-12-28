import { CheckCircle, MapPin, MapPinSimple } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { brl } from "../../lib/format";
import { AssinaturaPad } from "../../ui/AssinaturaPad";
import { Sheet } from "../../ui/ui";
import type { AssinaturaCampo } from "./carrinho";
import { permissaoLocalizacao, useLocalizacao } from "./assinatura";
import { FotoFachada } from "./FotoFachada";

type Props = {
  aberto: boolean;
  onFechar: () => void;
  cliente: string;
  total: number;
  /** Hash do documento como está agora (`hashDocumento`): vai junto com o traço. */
  hash: string;
  /** A foto da fachada de uma assinatura anterior que ainda está no aparelho: o vendedor vê e pode trocar ou remover. */
  fotoAnterior?: string;
  onConfirmar: (a: AssinaturaCampo) => void | Promise<void>;
};

/**
 * Assinatura do cliente na tela do vendedor (VC-07). Se o aparelho ainda vai perguntar sobre a localização, uma tela explica
 * antes («Registrar onde a venda foi feita?»); a leitura começa já e leva segundos, enquanto o cliente assina. Recusar ou não ter
 * GPS nunca impede de assinar: a tela diz «Sem localização» e a venda segue.
 */
export function AssinaturaSheet({ aberto, onFechar, cliente, total, hash, fotoAnterior, onConfirmar }: Props) {
  const [passo, setPasso] = useState<"carregando" | "permissao" | "quadro">("carregando");
  const [png, setPng] = useState<string | null>(null);
  const [foto, setFoto] = useState<string | null>(null);
  const [salvando, setSalvando] = useState(false);
  const { loc, atual, iniciar, semLocalizacao, zerar } = useLocalizacao();
  const trava = useRef(false);

  useEffect(() => {
    if (!aberto) return;
    let vivo = true;
    setPng(null);
    setFoto(fotoAnterior ?? null);
    setSalvando(false);
    trava.current = false;
    zerar();
    setPasso("carregando");
    void permissaoLocalizacao().then((p) => {
      if (!vivo) return;
      if (p === "granted") (iniciar(), setPasso("quadro"));
      else if (p === "prompt") setPasso("permissao");
      else (semLocalizacao(), setPasso("quadro")); // negada antes ou sem GPS: segue sem localização
    });
    return () => void (vivo = false);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reinicia só ao abrir a folha; os ajudantes do quadro mudam a cada render
  }, [aberto]);

  const confirmar = async () => {
    if (!png || trava.current) return;
    trava.current = true;
    setSalvando(true);
    const l = atual.current; // o que já foi lido; se a leitura ainda estiver rodando, segue sem ela
    try {
      await onConfirmar({
        imagem: png,
        em: new Date().toISOString(),
        hash,
        ...(foto ? { foto } : {}),
        ...(l.estado === "registrada" ? { lat: l.lat, lng: l.lng, precisao: l.precisao } : {}),
      });
    } finally {
      trava.current = false;
      setSalvando(false);
    }
  };

  const rodape =
    passo === "permissao" ? (
      <div className="assin-rodape">
        <button type="button" className="btn primary" onClick={() => (iniciar(), setPasso("quadro"))} data-testid="assinatura-permitir">
          <MapPin className="ic" />Permitir e continuar
        </button>
        <button type="button" className="btn" onClick={() => (semLocalizacao(), setPasso("quadro"))} data-testid="assinatura-sem-localizacao">
          Assinar sem localização
        </button>
      </div>
    ) : (
      <div className="assin-rodape">
        <button type="button" className="btn" onClick={onFechar} disabled={salvando} data-testid="assinatura-cancelar">Cancelar</button>
        <button type="button" className="btn primary" onClick={() => void confirmar()} disabled={!png || salvando || passo !== "quadro"} data-testid="assinatura-confirmar">
          {salvando ? "Salvando…" : "Confirmar assinatura"}
        </button>
      </div>
    );

  return (
    <Sheet open={aberto} onClose={onFechar} title="Assinatura do cliente" footer={rodape}>
      {passo === "permissao" ? (
        <div className="assin-perm" data-testid="assinatura-permissao">
          <span className="assin-perm-ic" aria-hidden><MapPinSimple className="ic" /></span>
          <h3>Registrar onde a venda foi feita?</h3>
          <p>
            Junto com a assinatura, o Nitrous registra a <b>localização do aparelho</b> como comprovação de que a venda foi realizada no cliente. O registro é exibido na tela.
            Se preferir, assine sem localização: a venda não é bloqueada.
          </p>
        </div>
      ) : passo === "quadro" ? (
        <div className="assin-corpo" data-testid="assinatura-quadro">
          <p className="assin-frase">
            Declaro que conferi este orçamento de <b>{cliente}</b>, no total de <b className="num">{brl(total)}</b>.
          </p>
          <AssinaturaPad onMudar={setPng} desabilitado={salvando} />
          {loc.estado === "registrada" ? (
            <p className="assin-gps ok" role="status" data-testid="assinatura-gps">
              <CheckCircle className="ic" weight="fill" />
              <span>Localização registrada<small>{loc.precisao ? `precisão ±${loc.precisao} m · ` : ""}uso exclusivo do Nitrous</small></span>
            </p>
          ) : loc.estado === "sem" ? (
            <p className="assin-gps" role="status" data-testid="assinatura-gps">
              <MapPinSimple className="ic" />
              <span>Sem localização<small>a venda segue normalmente</small></span>
            </p>
          ) : (
            <p className="assin-gps" role="status" data-testid="assinatura-gps">
              <MapPinSimple className="ic" />
              <span>Obtendo a localização…<small>é possível assinar sem aguardar</small></span>
            </p>
          )}
          <div className="assin-foto">
            <span>Foto da fachada <small>(opcional)</small></span>
            <FotoFachada foto={foto} onMudar={setFoto} testid="assinatura-foto-arquivo" desabilitado={salvando} />
          </div>
        </div>
      ) : (
        <div className="assin-corpo" />
      )}
    </Sheet>
  );
}
