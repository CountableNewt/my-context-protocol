class Myctx < Formula
  desc "Control MyContextProtocol projects and agent guidelines"
  homepage "https://mycontextprotocol.dev"
  version "0.1.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://mycontextprotocol.dev/cli/download/v0.1.0/darwin/arm64"
      sha256 "f6303723a9ddce591aa2c4936fb3227952fba12e75c3fbb698fa53acc7b1bc62"
    end
    on_intel do
      url "https://mycontextprotocol.dev/cli/download/v0.1.0/darwin/amd64"
      sha256 "7d7e321e359e29d565ca6f789d739cf9f3c1f1d4a34ce96ceb216c49dcab5edd"
    end
  end

  on_linux do
    on_arm do
      url "https://mycontextprotocol.dev/cli/download/v0.1.0/linux/arm64"
      sha256 "3e2c7e90d61defb8d789ef0eb5d9b2ff8b3b146c3d07f0cf2d3839d7116f62b3"
    end
    on_intel do
      url "https://mycontextprotocol.dev/cli/download/v0.1.0/linux/amd64"
      sha256 "412813612907f79171714fbb32cfe47a845da5bff263045edbf302cfca93e08c"
    end
  end

  def install
    bin.install "myctx"
    pkgshare.install "LICENSE"
  end

  test do
    assert_match %Q("version": "#{version}"), shell_output("#{bin}/myctx --version")
  end
end
