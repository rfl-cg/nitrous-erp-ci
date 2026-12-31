// Apoio dos E2E do leitor de código do campo (mobile-campo-leitor e mobile-campo-erro-consulta): GTIN válido e a câmera simulada.

// GTIN com dígito verificador (pesos 3 e 1 da direita para a esquerda), para não depender de códigos fixos
export const gtin = (base: string) => base + String((10 - (Array.from(base).reverse().reduce((s, c, i) => s + Number(c) * (i % 2 ? 1 : 3), 0) % 10)) % 10);

/** Câmera de mentira (canvas) e `BarcodeDetector` que devolve o que o teste põe em `window.__leituras`. */
export function simularCamera() {
  const w = window as unknown as Record<string, unknown>;
  w.__leituras = [] as string[];
  w.__camera = "ok";
  w.__tocha = false;
  w.BarcodeDetector = class {
    static async getSupportedFormats() {
      return ["ean_13", "ean_8", "upc_a", "upc_e", "itf", "code_128", "code_39", "qr_code"];
    }
    async detect() {
      const v = (w.__leituras as string[]).shift();
      return v ? [{ rawValue: v }] : [];
    }
  };
  navigator.mediaDevices.getUserMedia = async () => {
    if (w.__camera === "negada") throw new DOMException("bloqueada", "NotAllowedError");
    const c = document.createElement("canvas");
    c.width = 640;
    c.height = 480;
    const g = c.getContext("2d")!;
    setInterval(() => {
      g.fillStyle = `hsl(${Math.random() * 360} 30% 30%)`;
      g.fillRect(0, 0, 640, 480);
    }, 100);
    const stream = c.captureStream(15);
    const t = stream.getVideoTracks()[0];
    (t as unknown as { getCapabilities: () => unknown }).getCapabilities = () => ({ torch: true });
    const original = t.applyConstraints.bind(t);
    t.applyConstraints = async (restr) => {
      const adv = (restr as { advanced?: { torch?: boolean }[] } | undefined)?.advanced?.[0];
      if (adv && adv.torch !== undefined) w.__tocha = adv.torch;
      return original({});
    };
    return stream;
  };
}
