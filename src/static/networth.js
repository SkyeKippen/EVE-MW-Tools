// Draws the net worth chart on My Worth from the points the page embeds:
// net worth, and its liquid, assets, PLEX and active industry parts, over
// time.
(function () {
    const pointsEl = document.getElementById("networth-points");
    const points = pointsEl ? JSON.parse(pointsEl.textContent || "[]") || [] : [];

    // 1234567890 -> "1.23b ISK"
    function shortIsk(v) {
        const abs = Math.abs(v);
        const units = [[1e12, "t"], [1e9, "b"], [1e6, "m"], [1e3, "k"]];
        for (const [size, suffix] of units) {
            if (abs >= size) return (v / size).toFixed(2) + suffix + " ISK";
        }
        return v.toFixed(0) + " ISK";
    }

    function fullIsk(v) {
        return v.toLocaleString(undefined, {minimumFractionDigits: 2, maximumFractionDigits: 2}) + " ISK";
    }

    const canvas = document.getElementById("networth-chart");
    if (!canvas || !window.Chart || points.length === 0) return;

    const css = getComputedStyle(document.documentElement);
    const token = (name) => css.getPropertyValue(name).trim();
    const times = points.map((p) => Date.parse(p.time));

    // The window shows the points from the start of its From day to the end
    // of its To day, local time, and is never shorter than minWindowDays.
    const minWindowDays = 7;
    const dayKey = (d) => d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" +
        String(d.getDate()).padStart(2, "0");
    const parseDay = (key) => {
        const [y, m, d] = key.split("-").map(Number);
        return new Date(y, m - 1, d);
    };
    const addDays = (key, n) => {
        const d = parseDay(key);
        d.setDate(d.getDate() + n);
        return dayKey(d);
    };
    const firstDay = dayKey(new Date(times[0]));
    const lastDay = dayKey(new Date(times[times.length - 1]));
    let windowStart = times[0];
    let windowEnd = times[times.length - 1];

    function visible() {
        const shown = [];
        times.forEach((t, i) => {
            if (t >= windowStart && t <= windowEnd) shown.push(i);
        });
        return shown;
    }

    function line(label, key, color, width) {
        return {
            label,
            key,
            data: [],
            borderColor: color,
            backgroundColor: color,
            borderWidth: width,
            pointHoverRadius: 4,
            tension: 0,
        };
    }

    const dateFormat = new Intl.DateTimeFormat(undefined, {day: "numeric", month: "short"});
    const dateTimeFormat = new Intl.DateTimeFormat(undefined, {day: "numeric", month: "short", hour: "2-digit", minute: "2-digit"});

    const chart = new Chart(canvas, {
        type: "line",
        data: {
            datasets: [
                line("Net worth", "netWorth", token("--accent"), 3),
                line("Liquid", "liquid", token("--good"), 2),
                line("Assets", "assets", token("--pending"), 2),
                line("PLEX", "plex", token("--plex"), 2),
                line("Active Industry", "industry", token("--industry"), 2),
            ],
        },
        options: {
            maintainAspectRatio: false,
            animation: false,
            interaction: {mode: "index", intersect: false},
            color: token("--muted"),
            scales: {
                x: {
                    type: "linear",
                    min: windowStart,
                    max: windowEnd,
                    grid: {display: false},
                    ticks: {
                        color: token("--muted"),
                        maxTicksLimit: 8,
                        callback: (v) => (windowEnd - windowStart > 2 * 86400e3 ? dateFormat : dateTimeFormat).format(v),
                    },
                },
                y: {
                    grid: {color: token("--line")},
                    ticks: {color: token("--muted"), callback: (v) => shortIsk(v)},
                },
            },
            plugins: {
                legend: {position: "bottom", labels: {color: token("--text"), boxWidth: 12, boxHeight: 12}},
                tooltip: {
                    callbacks: {
                        title: (items) => dateTimeFormat.format(items[0].parsed.x),
                        label: (item) => item.dataset.label + ": " + fullIsk(item.parsed.y),
                    },
                },
            },
        },
    });

    // Draws only the points in the window, so the y axis fits them.
    function redraw() {
        const shown = visible();
        chart.data.datasets.forEach((dataset) => {
            dataset.data = shown.map((i) => ({x: times[i], y: points[i][dataset.key]}));
            dataset.pointRadius = shown.length > 48 ? 0 : 2;
        });
        chart.options.scales.x.min = windowStart;
        chart.options.scales.x.max = windowEnd;
        chart.update();
    }

    const controls = document.getElementById("networth-window");
    const fromInput = document.getElementById("networth-from");
    const toInput = document.getElementById("networth-to");
    // With less than a week saved there's nothing to narrow down.
    if (!controls || !fromInput || !toInput || addDays(firstDay, minWindowDays) > lastDay) {
        redraw();
        return;
    }
    controls.hidden = false;
    fromInput.min = firstDay;
    fromInput.max = addDays(lastDay, -minWindowDays);
    toInput.min = addDays(firstDay, minWindowDays);
    toInput.max = lastDay;

    const clamp = (key, min, max) => (key < min ? min : key > max ? max : key);

    // Sets the window to the days, keeping it inside what's saved and at
    // least minWindowDays long; moved says which end the user changed, so
    // the other end gives way.
    function setWindow(from, to, moved) {
        from = clamp(from || firstDay, firstDay, fromInput.max);
        to = clamp(to || lastDay, toInput.min, lastDay);
        if (addDays(from, minWindowDays) > to) {
            if (moved === "to") from = addDays(to, -minWindowDays);
            else to = addDays(from, minWindowDays);
        }
        fromInput.value = from;
        toInput.value = to;
        windowStart = Math.max(times[0], parseDay(from).getTime());
        windowEnd = Math.min(times[times.length - 1], parseDay(addDays(to, 1)).getTime() - 1);
        redraw();
    }

    fromInput.addEventListener("change", () => setWindow(fromInput.value, toInput.value, "from"));
    toInput.addEventListener("change", () => setWindow(fromInput.value, toInput.value, "to"));
    controls.querySelectorAll("[data-days]").forEach((button) => {
        button.addEventListener("click", () => {
            const days = button.dataset.days;
            if (days === "all") setWindow(firstDay, lastDay);
            else setWindow(addDays(lastDay, -Number(days)), lastDay, "to");
        });
    });
    setWindow(firstDay, lastDay);
})();
