# Homebrew cask template, filled at release: the Release workflow sets `version`
# and `sha256` (the SHA-256 of Eddy-macOS.dmg as listed in SHA256SUMS) and
# attaches the filled eddy.rb to the release. The zero placeholder below
# never matches a real download, so an unfilled cask fails closed.
cask "eddy" do
  version "0.0.0"
  sha256 "0000000000000000000000000000000000000000000000000000000000000000"

  url "https://github.com/d3uceY/eddy/releases/download/v#{version}/Eddy-macOS.dmg",
      verified: "github.com/d3uceY/eddy/"
  name "Eddy"
  desc "Open-source voice and screen agent that clicks and types in your apps"
  homepage "https://eddy.run/"

  livecheck do
    url :url
    strategy :github_latest
  end

  depends_on arch: :arm64
  depends_on macos: ">= :sonoma"

  app "Eddy.app"

  zap trash: [
    "~/.config/eddy",
    "~/.eddy",
    "~/Library/Application Support/Eddy",
    "~/Library/Logs/Eddy",
    "~/Library/Preferences/ai.eddy.app.plist",
  ]

  caveats <<~EOS
    Eddy is not notarized yet. The first time you open it, macOS blocks it:
    open System Settings > Privacy & Security and click Open Anyway.
  EOS
end
