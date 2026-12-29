document.addEventListener('DOMContentLoaded', () => {
	const canvas = document.getElementById('globe-canvas');
	const loginDiv = document.getElementById('login'); // <-- Fills loginDiv from <div id="login"> in index.html

	if (!canvas) {
		return;
	}

	const ctx = canvas.getContext('2d');
	const SIZE = 360;
	const dpr = Math.min(window.devicePixelRatio || 1, 2);
	canvas.width = SIZE * dpr;
	canvas.height = SIZE * dpr;
	ctx.scale(dpr, dpr);

	const R = 110;
	const cx = SIZE / 2;
	const cy = SIZE / 2;
	const tilt = 0.3;

	// Angular speed in radians per second
	const GLOBE_SPEED = 0.1;

	// Deterministic Fibonacci-sphere distribution and velocities (in radians/second)
	const DOT_COUNT = 18;
	const GOLDEN_ANGLE = Math.PI * (3 - Math.sqrt(5));

	const dots = Array.from({ length: DOT_COUNT }, (_, i) => {
		const t = (i + 0.5) / DOT_COUNT;

		return {
			lat: Math.asin(1 - 2 * t) * 0.85,
			lon: (i * GOLDEN_ANGLE) % (Math.PI * 2),
			vLat: Math.sin(i * 1.7) * 0.24,
			vLon: (i % 2 === 0 ? 1 : -1) * (0.30 + (i % 5) * 0.12),
			pulse: (i / DOT_COUNT) * Math.PI * 2
		};

	});

	function project(lat, lon, rotY) {
		const x0 = R * Math.cos(lat) * Math.sin(lon + rotY);
		const y0 = R * Math.sin(lat);
		const z0 = R * Math.cos(lat) * Math.cos(lon + rotY);

		// Apply axial tilt
		const y = y0 * Math.cos(tilt) - z0 * Math.sin(tilt);
		const z = y0 * Math.sin(tilt) + z0 * Math.cos(tilt);
		return { x: cx + x0, y: cy - y, z };
	}

	// Draw wireframe curves segment-by-segment with continuous 3D depth shading
	function drawWireCurve(points) {

		for (let j = 0; j < points.length - 1; j++) {
			const p1 = points[j];
			const p2 = points[j + 1];
			const midZ = (p1.z + p2.z) * 0.5;
			const alpha = 0.06 + 0.28 * Math.max(0, midZ / R);
			ctx.beginPath();
			ctx.moveTo(p1.x, p1.y);
			ctx.lineTo(p2.x, p2.y);
			ctx.strokeStyle = `rgba(0, 220, 255, ${alpha.toFixed(3)})`;
			ctx.stroke();
		}

	}

	let rotY = 0;
	let lastTime = null;
	let animId = null;

	function isLoginVisible() {
		return !loginDiv || getComputedStyle(loginDiv).display !== 'none';
	}

	function startAnimation() {

		if (animId === null && isLoginVisible()) {
			lastTime = null;
			animId = requestAnimationFrame(draw);
		}

	}

	function stopAnimation() {

		if (animId !== null) {
			cancelAnimationFrame(animId);
			animId = null;
		}

	}

	function draw(now) {

		if (!isLoginVisible()) {
			stopAnimation();
			return;
		}

		if (lastTime === null) {
			lastTime = now;
		}

		const dt = Math.min((now - lastTime) / 1000, 0.1);
		lastTime = now;

		ctx.clearRect(0, 0, SIZE, SIZE);
		rotY = (rotY + GLOBE_SPEED * dt) % (Math.PI * 2);

		// Background spotlight
		const bgGlow = ctx.createRadialGradient(cx, cy, R * 0.1, cx, cy, SIZE * 0.5);
		bgGlow.addColorStop(0, 'rgba(12, 34, 56, 0.90)');
		bgGlow.addColorStop(0.5, 'rgba(4, 14, 26, 0.45)');
		bgGlow.addColorStop(1, 'rgba(0, 0, 0, 0)');
		ctx.fillStyle = bgGlow;
		ctx.fillRect(0, 0, SIZE, SIZE);

		// Draw wireframe meridians
		ctx.lineWidth = 1;

		for (let i = 0; i < 12; i++) {
			const lon = (i / 12) * Math.PI * 2;
			const pts = [];

			for (let j = 0; j <= 36; j++) {
				const lat = -Math.PI / 2 + (j / 36) * Math.PI;
				pts.push(project(lat, lon, rotY));
			}

			drawWireCurve(pts);
		}

		// Draw wireframe parallels (latitude circles)
		for (let i = -2; i <= 2; i++) {
			const lat = (i / 3) * (Math.PI / 2);
			const pts = [];

			for (let j = 0; j <= 48; j++) {
				const lon = (j / 48) * Math.PI * 2;
				pts.push(project(lat, lon, rotY));
			}

			drawWireCurve(pts);
		}

		// Update and draw glowing dots
		dots.forEach(d => {
			d.lat += d.vLat * dt;

			if (d.lat > 1.4) {
				d.lat = 1.4;
				d.vLat *= -1;
			} else if (d.lat < -1.4) {
				d.lat = -1.4;
				d.vLat *= -1;
			}

			d.lon = (d.lon + d.vLon * dt) % (Math.PI * 2);
			const p = project(d.lat, d.lon, rotY);

			if (p.z > -15) {
				const alpha = (0.4 + 0.6 * Math.abs(Math.sin(now * 0.003 + d.pulse))) * (p.z > 0 ? 1 : 0.25);
				ctx.shadowBlur = 10;
				ctx.shadowColor = '#7df9ff';
				ctx.fillStyle = `rgba(180, 252, 255, ${alpha.toFixed(3)})`;
				ctx.beginPath();
				ctx.arc(p.x, p.y, p.z > 0 ? 2.6 : 1.6, 0, Math.PI * 2);
				ctx.fill();
				ctx.shadowBlur = 0;
			}

		});

		// Draw glowing title below the sphere
		ctx.save();
		ctx.font = '600 18px sans-serif';
		ctx.textAlign = 'center';
		ctx.textBaseline = 'middle';
		ctx.shadowBlur = 12;
		ctx.shadowColor = 'rgba(0, 216, 255, 0.8)';
		ctx.fillStyle = '#ffffff';
		ctx.fillText('location-visualizer', cx, cy + R + 50);
		ctx.restore();

		animId = requestAnimationFrame(draw);
	}
	
	// Watch #login for display changes (hide on login, show on logout)
	if (loginDiv) {

		const observer = new MutationObserver(() => {

			if (isLoginVisible()) {
				startAnimation();
			} else {
				stopAnimation();
			}

		});

		observer.observe(loginDiv, { attributes: true, attributeFilter: ['style', 'class'] });
	}

	startAnimation();
});