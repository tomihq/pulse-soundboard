(() => {
  const demo = document.querySelector("#pulse-demo");
  const masterSlider = demo.querySelector("#demo-master");
  const masterValue = demo.querySelector("#demo-master-value");
  const message = demo.querySelector("#demo-message");
  const editor = demo.querySelector(".demo-editor");
  const editorTitle = editor.querySelector("h3");
  const clipSlider = editor.querySelector("#demo-clip-volume");
  const clipValue = editor.querySelector("#demo-clip-value");
  const shortcutSelect = editor.querySelector("#demo-shortcut");

  const sine = (cycles) => Math.sin(2 * Math.PI * cycles);
  const decay = (time, rate) => Math.exp(-rate * time);
  const motifs = [
    [0.88, (t) => sine([261.63, 329.63, 392, 523.25][Math.floor(t / .22)] * t) * decay(t % .22, 4)],
    [1.15, (t) => sine(42 * t + 8 * (1 - decay(t, 9))) * decay(t, 3)],
    [0.95, (t) => (sine(780*t) + .55*sine(1327*t) + .3*sine(2429*t)) * decay(t, 5) / 1.85],
    [0.24, (t) => sine(180*t + 2*(1-decay(t, 32))) * decay(t, 14)],
    [0.86, (t) => (sine(372*t) + .45*sine(744*t) + .22*sine(1116*t)) * (.65 + .25*sine(7*t)) * decay(t, 1.2) / 1.67],
    [1.18, (t) => (sine(440*t + .12*sine(5*t)) + .4*sine(659.25*t)) * Math.min(1, t*9) * decay(t, 1.2) / 1.4],
    [1.02, (t) => (sine(830.61*t) * decay(t, 6) + (t >= .15 ? sine(1244.51*(t-.15)) * decay(t-.15, 4) : 0)) / 1.6],
    [0.43, (t) => (sine(92*t + 2*(1-decay(t, 19))) + .4*sine(310*t)) * decay(t, 8) / 1.4],
  ];
  const pads = Array.from(demo.querySelectorAll(".pad"), (element, index) => ({
    element,
    trigger: element.querySelector(".pad-trigger"),
    options: element.querySelector(".pad-options"),
    status: element.querySelector(".pad-status"),
    name: element.querySelector("strong").textContent,
    key: "F" + (index + 1),
    volume: 1,
    buffer: null,
    voice: null,
  }));
  const keys = pads.map((pad) => pad.key);
  for (const key of keys) shortcutSelect.add(new Option(key, key));

  let context;
  let master;
  let editingPad;
  let frameId = null;
  const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");

  function prepareAudio() {
    if (!context) {
      const Audio = window.AudioContext || window.webkitAudioContext;
      if (!Audio) throw new Error("Web Audio is unavailable.");
      context = new Audio();
      master = context.createGain();
      master.gain.value = Number(masterSlider.value) / 100;
      const compressor = context.createDynamicsCompressor();
      master.connect(compressor).connect(context.destination);
    }
    return context.state === "running" ? Promise.resolve() : context.resume();
  }

  function sample(pad) {
    if (pad.buffer) return pad.buffer;
    const [duration, oscillator] = motifs[Number(pad.element.dataset.clip)];
    const frames = Math.round(duration * context.sampleRate);
    const buffer = context.createBuffer(1, frames, context.sampleRate);
    const values = buffer.getChannelData(0);
    for (let frame = 0; frame < frames; frame++) {
      const time = frame / context.sampleRate;
      const fade = Math.min(1, time / .006, (frames - frame - 1) / (context.sampleRate * .045));
      values[frame] = oscillator(time) * fade * .43;
    }
    pad.buffer = buffer;
    return buffer;
  }

  function updateProgress() {
    frameId = null;
    if (reducedMotion.matches) return;
    let active = false;
    for (const pad of pads) {
      if (!pad.voice) continue;
      const progress = (context.currentTime - pad.voice.start) / pad.buffer.duration;
      pad.element.style.setProperty("--progress", Math.max(0, Math.min(1, progress)));
      active = true;
    }
    if (active) frameId = requestAnimationFrame(updateProgress);
  }

  async function play(pad) {
    try {
      await prepareAudio();
      const source = context.createBufferSource();
      source.buffer = sample(pad);
      const gain = context.createGain();
      gain.gain.value = pad.volume;
      source.connect(gain).connect(master);
      if (pad.voice) pad.voice.source.stop();
      pad.voice = { source, gain, start: context.currentTime };
      source.onended = () => {
        source.disconnect();
        gain.disconnect();
        if (pad.voice?.source !== source) return;
        pad.voice = null;
        pad.status.textContent = "Play";
        pad.element.classList.remove("on");
        pad.element.style.removeProperty("--progress");
      };
      pad.element.style.setProperty("--progress", 0);
      source.start();
      pad.status.textContent = "Playing";
      pad.element.classList.add("on");
      message.hidden = true;
      if (frameId === null && !reducedMotion.matches) frameId = requestAnimationFrame(updateProgress);
    } catch {
      message.textContent = "Couldn’t play this clip. Try again in a browser with audio enabled.";
      message.hidden = false;
    }
  }

  function refreshShortcut(pad) {
    pad.trigger.querySelector("kbd").textContent = pad.key;
    pad.trigger.setAttribute("aria-keyshortcuts", pad.key);
  }

  for (const pad of pads) {
    pad.trigger.addEventListener("click", () => play(pad));
    pad.options.addEventListener("click", () => {
      editingPad = pad;
      editorTitle.textContent = pad.name + " settings";
      clipSlider.value = Math.round(pad.volume * 100);
      clipValue.value = clipSlider.value + "%";
      shortcutSelect.value = pad.key;
      editor.showModal();
    });
  }

  demo.addEventListener("keydown", (event) => {
    if (event.repeat || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || editor.open) return;
    const pad = pads.find((item) => item.key === event.key);
    if (!pad) return;
    event.preventDefault();
    play(pad);
  });

  masterSlider.addEventListener("input", () => {
    masterValue.value = masterSlider.value + "%";
    if (master) master.gain.setTargetAtTime(Number(masterSlider.value) / 100, context.currentTime, .015);
  });
  clipSlider.addEventListener("input", () => {
    clipValue.value = clipSlider.value + "%";
    editingPad.volume = Number(clipSlider.value) / 100;
    if (editingPad.voice) {
      editingPad.voice.gain.gain.setTargetAtTime(editingPad.volume, context.currentTime, .015);
    }
  });
  shortcutSelect.addEventListener("change", () => {
    const other = pads.find((pad) => pad.key === shortcutSelect.value);
    if (other === editingPad) return;
    other.key = editingPad.key;
    editingPad.key = shortcutSelect.value;
    refreshShortcut(other);
    refreshShortcut(editingPad);
  });
  reducedMotion.addEventListener("change", () => {
    if (!reducedMotion.matches && frameId === null) updateProgress();
  });
})();
