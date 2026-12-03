/** The same page runs in the browser iframe and the desktop native guest. */
export const WEB_SLOT_PAGE = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Web tile alignment</title>
<style>
  * { box-sizing: border-box }
  body { margin: 0; color: #f0fbff; font: 16px system-ui; background: #16445b }
  main {
    min-height: 100vh; display: grid; align-content: center; justify-items: center;
    padding: 24px; text-align: center; border: 3px solid #87dafa;
    background: repeating-linear-gradient(0deg, #16445b 0 31px, #1f5269 31px 32px);
  }
  h1 { font-size: clamp(24px, 5vw, 56px); margin: 0 }
  output { font: 700 1.4rem monospace; margin-top: 1rem }
</style>
<main>
  <h1>Web tile alignment</h1>
  <output id="step">Step 1 / 8</output>
</main>
<script>
  let step = 1;
  setInterval(() => {
    step = step % 8 + 1;
    location.hash = "step-" + step;
    document.getElementById("step").textContent = "Step " + step + " / 8";
  }, 500);
</script>
</html>`;

export const WEB_SLOT_RELOAD_DELAY_MS = 1_400;
