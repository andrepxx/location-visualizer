document.addEventListener('DOMContentLoaded', () => {
	const canvas = document.getElementById('globe-canvas');
	const loginDiv = document.getElementById('login');

	if (!canvas) {
		return;
	}

	const ctx = canvas.getContext('2d');
	const SIZE = 360;
	const dpr = Math.min((window.devicePixelRatio || 1), 2);
	canvas.width = SIZE * dpr;
	canvas.height = SIZE * dpr;
	ctx.scale(dpr, dpr);

	const piHalf = 0.5 * Math.PI;
	const twoPi = 2.0 * Math.PI;

	const R = 110;
	const cx = SIZE / 2;
	const cy = SIZE / 2;
	const tilt = 0.3;

	// Angular speed in radians per second
	const GLOBE_SPEED = 0.1;

	// Deterministic Fibonacci-sphere distribution and velocities (in radians / second)
	const DOT_COUNT = 18;
	const GOLDEN_ANGLE = Math.PI * (3 - Math.sqrt(5));

	// Flash dots in red on login failure
	const ERROR_FLASH_DURATION = 1000;
	let errorUntil = 0;

	canvas.addEventListener('loginfailed', () => {
		errorUntil = performance.now() + ERROR_FLASH_DURATION;
	});

	const dots = Array.from({ length: DOT_COUNT }, (_, i) => {
		const t = (i + 0.5) / DOT_COUNT;

		return {
			lat: Math.asin(1 - (2.0 * t)) * 0.85,
			lon: (i * GOLDEN_ANGLE) % twoPi,
			vLat: Math.sin(i * 1.7) * 0.24,
			vLon: (((i % 2) === 0) ? 1 : -1) * (0.30 + ((i % 5) * 0.12)),
			pulse: (i / DOT_COUNT) * Math.PI * 2
		};

	});

	function project(lat, lon, rotY) {
		const x0 = R * Math.cos(lat) * Math.sin(lon + rotY);
		const y0 = R * Math.sin(lat);
		const z0 = R * Math.cos(lat) * Math.cos(lon + rotY);

		// Apply axial tilt.
		const y = y0 * Math.cos(tilt) - z0 * Math.sin(tilt);
		const z = y0 * Math.sin(tilt) + z0 * Math.cos(tilt);

		const resX = cx + x0;
		const resY = cy - y;

		const result = {
			x: resX,
			y: resY,
			z: z
		};

		return result;
	}

	/*
	 * Draw wireframe curves segment-by-segment with depth shading.
	 */
	function drawWireCurve(points) {

		for (let j = 0; j < points.length - 1; j++) {
			const p1 = points[j];
			const p2 = points[j + 1];
			const p1z = p1.z;
			const p2z = p2.z;
			const midZ = 0.5 * (p1z + p2z);
			const midZOverR = midZ / R;
			const alpha = 0.06 + 0.28 * Math.max(0, midZOverR);
			const alphaString = alpha.toFixed(3);
			ctx.beginPath();
			ctx.moveTo(p1.x, p1.y);
			ctx.lineTo(p2.x, p2.y);
			ctx.strokeStyle = 'rgba(0, 220, 255, ' + alphaString + ')';
			ctx.stroke();
		}

	}

	let rotY = 0;
	let lastTime = null;
	let animId = null;

	function isLoginVisible() {
		const disp = getComputedStyle(loginDiv).display;
		return !loginDiv || (disp !== 'none');
	}

	function startAnimation() {
		errorUntil = 0;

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
		rotY = (rotY + (GLOBE_SPEED * dt)) % twoPi;

		// Background spotlight
		const HALF_SIZE = 0.5 * SIZE;
		const R_TENTH = 0.1 * R;
		const bgGlow = ctx.createRadialGradient(cx, cy, R_TENTH, cx, cy, HALF_SIZE);
		bgGlow.addColorStop(0, 'rgba(12, 34, 56, 0.90)');
		bgGlow.addColorStop(0.5, 'rgba(4, 14, 26, 0.45)');
		bgGlow.addColorStop(1, 'rgba(0, 0, 0, 0)');
		ctx.fillStyle = bgGlow;
		ctx.fillRect(0, 0, SIZE, SIZE);

		// Draw wireframe meridians
		ctx.lineWidth = 1;

		for (let i = 0; i < 12; i++) {
			const lon = (i / 12) * twoPi;
			const pts = [];

			for (let j = 0; j <= 36; j++) {
				const lat = -piHalf + ((j / 36.0) * Math.PI);
				pts.push(project(lat, lon, rotY));
			}

			drawWireCurve(pts);
		}

		// Draw wireframe parallels (latitude circles).
		for (let i = -2; i <= 2; i++) {
			const lat = (i / 3.0) * piHalf;
			const pts = [];

			for (let j = 0; j <= 48; j++) {
				const lon = (j / 48.0) * twoPi;
				pts.push(project(lat, lon, rotY));
			}

			drawWireCurve(pts);
		}

		// Compute smooth fade factor while error flash is active.
		const timeDiff = errorUntil - now;
		const errorRemaining = Math.max(0, timeDiff);
		const errorFactor = Math.min(1, errorRemaining / ERROR_FLASH_DURATION);
		const dotR = Math.round(180 + (255 - 180) * errorFactor);
		const dotG = Math.round(252 + (65 - 252) * errorFactor);
		const dotB = Math.round(255 + (65 - 255) * errorFactor);
		const glowR = Math.round(125 + (255 - 125) * errorFactor);
		const glowG = Math.round(249 + (40 - 249) * errorFactor);
		const glowB = Math.round(255 + (40 - 255) * errorFactor);
		const glowRString = glowR.toString();
		const glowGString = glowG.toString();
		const glowBString = glowB.toString();
		const dotShadowColor = 'rgb(' + glowRString + ', ' + glowGString + ', ' + glowBString + ')';

		/*
		 * Update and draw glowing dots.
		 */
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
				const x = p.x;
				const y = p.y;
				const z = p.z;
				const pulse = d.pulse;
				const alpha = (0.4 + 0.6 * Math.abs(Math.sin(now * 0.003 + pulse))) * (z > 0 ? 1 : 0.25);
				const alphaFixed = alpha.toFixed(3);
				ctx.shadowBlur = 10;
				ctx.shadowColor = dotShadowColor;
				const dotRString = dotR.toString();
				const dotGString = dotG.toString();
				const dotBString = dotB.toString();
				ctx.fillStyle = 'rgba(' + dotRString + ', ' + dotGString + ', ' + dotBString + ', ' + alphaFixed + ')';
				ctx.beginPath();
				const zArc = z > 0 ? 2.6 : 1.6;
				ctx.arc(x, y, zArc, 0, twoPi);
				ctx.fill();
				ctx.shadowBlur = 0;
			}

		});

		// Draw glowing title below the sphere.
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

	/*
	 * Watch #login for display changes (hide on login, show on logout).
	 */
	if (loginDiv) {

		/*
		 * The observer
		 */
		const observer = new MutationObserver(() => {
			const visible = isLoginVisible();
			
			/*
			 * Start animation if login is visible, stop if hidden.
			 */
			if (visible) {
				startAnimation();
			} else {
				stopAnimation();
			}

		});

		/*
		 * Observer filter.
		 */
		const filter = [
				'style',
				'class'
		];

		/*
		 * Observer options
		 */
		const options = {
			attributes: true,
			attributeFilter: filter
		}

		observer.observe(loginDiv, options);
	}

	startAnimation();
});