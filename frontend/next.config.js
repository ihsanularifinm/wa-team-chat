const path = require('path');

/** @type {import('next').NextConfig} */
const nextConfig = {
	reactStrictMode: true,
	// Pin file-tracing root ke folder ini. Tanpa ini, Next 15 mendeteksi
	// multiple lockfiles dan warning "inferred workspace root may not be correct".
	outputFileTracingRoot: path.join(__dirname),
	// Backend API base URL - di-rewrite supaya client cukup pakai /api/* relative.
	// Ini menghindari CORS preflight di environment dev (cookie/Bearer header
	// tetap forward ke localhost:8080).
	async rewrites() {
		const backend = process.env.BACKEND_URL || 'http://localhost:8080';
		return [
			{ source: '/api/:path*', destination: `${backend}/api/:path*` },
			{ source: '/healthz', destination: `${backend}/healthz` },
		];
	},
};

module.exports = nextConfig;
