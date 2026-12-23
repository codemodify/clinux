package main

import (
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/talk"
)

// emojiList is each emoji and the words it is found by, one a line.
const emojiList = `😀 grinning smile happy
😃 smiley happy joy
😄 smile happy laugh
😁 grin teeth
😆 laughing satisfied
😅 sweat smile relief
😂 joy tears laugh
🤣 rolling floor laughing rofl
🙂 slightly smiling
🙃 upside down
😉 wink
😊 blush smiling eyes
😇 innocent halo angel
🥰 love hearts adore
😍 heart eyes love
🤩 star struck
😘 kiss blow
😋 yum tasty
😛 tongue
😜 wink tongue crazy
🤪 zany crazy
🤑 money
🤗 hug hugging
🤭 hand over mouth oops
🤫 shush quiet
🤔 thinking hmm
🤐 zipper mouth secret
🤨 raised eyebrow doubt
😐 neutral
😑 expressionless
😶 no mouth speechless
😏 smirk
😒 unamused
🙄 eye roll
😬 grimace awkward
😌 relieved
😔 pensive sad
😪 sleepy
😴 sleeping tired zzz
😷 mask sick
🤒 thermometer ill fever
🤕 bandage hurt
🤢 nauseated sick
🤮 vomit
🥵 hot heat
🥶 cold freezing
😵 dizzy
🤯 mind blown exploding
🤠 cowboy
🥳 party celebrate
😎 cool sunglasses
🤓 nerd glasses
🧐 monocle
😕 confused
😟 worried
🙁 frown
😮 open mouth surprised
😲 astonished shocked
😳 flushed embarrassed
🥺 pleading puppy eyes
😦 frowning open mouth
😧 anguished
😨 fearful scared
😰 anxious sweat
😥 sad relieved
😢 cry tear
😭 sob crying loud
😱 scream fear
😖 confounded
😣 persevere
😞 disappointed
😓 downcast sweat
😩 weary
😫 tired
🥱 yawn bored
😤 triumph steam
😡 pout angry rage
😠 angry mad
🤬 cursing swearing
😈 smiling devil
👿 imp devil angry
💀 skull dead
💩 poop
🤡 clown
👻 ghost
👽 alien
🤖 robot
😺 cat smile
❤️ red heart love
🧡 orange heart
💛 yellow heart
💚 green heart
💙 blue heart
💜 purple heart
🖤 black heart
🤍 white heart
💔 broken heart
💕 two hearts
💖 sparkling heart
💯 hundred perfect
💢 anger
💥 boom collision
💫 dizzy stars
💦 sweat drops
💤 zzz sleep
👋 wave hello bye
🤚 raised back of hand
✋ raised hand stop high five
🖖 vulcan
👌 ok perfect
🤌 pinched fingers
✌️ victory peace
🤞 crossed fingers luck
🤟 love you
🤘 rock horns
🤙 call me
👈 point left
👉 point right
👆 point up
👇 point down
☝️ index up
👍 thumbs up yes like good
👎 thumbs down no dislike bad
✊ fist raised
👊 punch fist bump
👏 clap applause
🙌 raised hands celebrate
👐 open hands
🤲 palms up
🤝 handshake deal
🙏 pray please thanks folded hands
✍️ writing
💪 muscle strong flex
🧠 brain smart
👀 eyes look
👁️ eye
👶 baby
🧒 child
👦 boy
👧 girl
🧑 person
👨 man
👩 woman
🧓 older person
👮 police
👷 construction worker
💂 guard
🕵️ detective
👩‍💻 woman technologist developer
👨‍💻 man technologist developer
🧑‍🍳 cook chef
🎅 santa christmas
🤶 mrs claus christmas
🧙 mage wizard
🧚 fairy
🧛 vampire
🧟 zombie
🙋 raising hand
🤷 shrug
🤦 facepalm
🙇 bow
🐶 dog puppy
🐱 cat kitten
🐭 mouse
🐹 hamster
🐰 rabbit bunny
🦊 fox
🐻 bear
🐼 panda
🐨 koala
🐯 tiger
🦁 lion
🐮 cow
🐷 pig
🐸 frog
🐵 monkey
🐔 chicken
🐧 penguin
🐦 bird
🦆 duck
🦉 owl
🐴 horse
🦄 unicorn
🐝 bee
🐛 bug
🦋 butterfly
🐌 snail
🐞 ladybug
🐢 turtle
🐍 snake
🐙 octopus
🐬 dolphin
🐳 whale
🐟 fish
🦈 shark
🌵 cactus
🎄 christmas tree
🌲 evergreen tree
🌳 tree
🌴 palm tree
🌱 seedling plant
🍀 four leaf clover luck
🍁 maple leaf autumn
🌸 cherry blossom flower
🌹 rose flower
🌻 sunflower
🌞 sun face
🌝 full moon face
🌙 crescent moon night
⭐ star
🌟 glowing star
✨ sparkles
⚡ lightning zap
🔥 fire hot lit
🌈 rainbow
☀️ sun sunny
⛅ partly cloudy
☁️ cloud
🌧️ rain
⛈️ storm thunder
❄️ snowflake snow
☃️ snowman
💧 droplet water
🌊 wave ocean sea
🍏 green apple
🍎 red apple
🍐 pear
🍊 orange tangerine
🍋 lemon
🍌 banana
🍉 watermelon
🍇 grapes
🍓 strawberry
🍒 cherries
🍑 peach
🥭 mango
🍍 pineapple
🥥 coconut
🥝 kiwi
🍅 tomato
🥑 avocado
🥦 broccoli
🌽 corn
🥕 carrot
🥔 potato
🍞 bread
🥐 croissant
🧀 cheese
🥚 egg
🍳 cooking frying pan
🥓 bacon
🍔 hamburger burger
🍟 fries
🍕 pizza
🌭 hot dog
🌮 taco
🌯 burrito
🍝 spaghetti pasta
🍜 ramen noodles
🍣 sushi
🍦 ice cream
🍩 doughnut donut
🍪 cookie
🎂 birthday cake
🍰 cake shortcake
🍫 chocolate
🍬 candy
🍿 popcorn
☕ coffee hot beverage tea
🍵 tea
🍺 beer
🍻 cheers beers
🥂 champagne toast cheers
🍷 wine
🥃 whisky tumbler
🍸 cocktail
⚽ soccer football
🏀 basketball
🏈 american football
⚾ baseball
🎾 tennis
🏐 volleyball
🎱 pool billiards
🏓 ping pong table tennis
🏆 trophy win
🥇 gold medal first
🥈 silver medal second
🥉 bronze medal third
🎯 bullseye target dart
🎮 video game controller
🎲 dice game
🧩 puzzle piece
🎨 art palette paint
🎬 clapper film movie
🎤 microphone sing karaoke
🎧 headphones music
🎵 music note
🎶 notes music
🎹 piano keyboard
🎸 guitar
🥁 drum
🚗 car
🚕 taxi
🚌 bus
🚓 police car
🚑 ambulance
🚒 fire engine
🚲 bicycle bike
🛴 scooter
🏍️ motorcycle
✈️ airplane plane flight
🚀 rocket launch ship
🛸 ufo flying saucer
🚢 ship
⛵ sailboat
🚂 train locomotive
🏠 house home
🏢 office building
🏥 hospital
🏫 school
⛪ church
🗽 statue of liberty
🗼 tower
🏰 castle
⌚ watch
📱 phone mobile
💻 laptop computer
⌨️ keyboard
🖥️ desktop computer
🖨️ printer
🖱️ mouse computer
💾 floppy disk save
💿 cd disc
📷 camera photo
🎥 movie camera video
📺 television tv
📻 radio
⏰ alarm clock
⏳ hourglass time
🔋 battery
🔌 plug electric
💡 light bulb idea
🔦 flashlight torch
💸 money flying
💵 dollar banknote
💳 credit card
💎 gem diamond
🔧 wrench tool
🔨 hammer tool
🛠️ tools
⚙️ gear settings
🔩 nut bolt
🧲 magnet
🔬 microscope science
🔭 telescope
💊 pill medicine
💉 syringe vaccine
🧪 test tube
🔑 key
🔒 locked lock
🔓 unlocked
🔔 bell notification
🔕 bell off mute
📌 pushpin pin
📎 paperclip attach
✂️ scissors cut
📁 folder file
📂 open folder
📅 calendar date
📈 chart increasing up
📉 chart decreasing down
📊 bar chart
📋 clipboard
📝 memo note write
✏️ pencil
🖊️ pen
📚 books
📖 open book read
🔖 bookmark
📦 package box
📧 email mail
📨 incoming envelope
📬 mailbox
✅ check mark done yes
❌ cross mark no wrong
❓ question
❗ exclamation important
⚠️ warning
🚫 prohibited no
⛔ no entry stop
♻️ recycle
➕ plus add
➖ minus
✖️ multiply
➗ divide
♾️ infinity
🔴 red circle
🟠 orange circle
🟡 yellow circle
🟢 green circle
🔵 blue circle
🟣 purple circle
⚫ black circle
⚪ white circle
🏁 chequered flag finish
🚩 red flag
🎉 party popper tada celebrate
🎊 confetti ball
🎁 gift present
🎈 balloon
🎀 ribbon
🕯️ candle
🎃 jack o lantern halloween pumpkin
`

type emoji struct{ glyph, words string }

func emojis() []emoji {
	var out []emoji
	for _, line := range strings.Split(emojiList, "\n") {
		if glyph, words, ok := strings.Cut(line, " "); ok {
			out = append(out, emoji{glyph, words})
		}
	}
	return out
}

// findEmoji are those whose words begin with each word typed, all with nothing typed.
func findEmoji(typed string) []emoji {
	words := strings.Fields(strings.ToLower(typed))
	var out []emoji
	for _, e := range emojis() {
		known := strings.Fields(e.words)
		all := true
		for _, w := range words {
			found := false
			for _, k := range known {
				found = found || strings.HasPrefix(k, w)
			}
			all = all && found
		}
		if all {
			out = append(out, e)
		}
	}
	return out
}

// Keys, as Linux numbers them, that paste.
const (
	keyLeftCtrl  = 29
	keyLeftShift = 42
	keyV         = 47
)

// emojiCard finds an emoji by its name; Enter copies it and pastes it where the person
// was typing.
func (s *shell) emojiCard() *card {
	var found []emoji
	list := newRows(48, 8, func(i int) {
		glyph := found[i].glyph
		s.close()
		s.remember(glyph)
		s.send(talk.Order{Copy: &glyph})
		s.paste()
	})
	find := func(text string) {
		found = findEmoji(text)
		var lines []row
		for _, e := range found {
			name, _, _ := strings.Cut(e.words, " ")
			lines = append(lines, row{title: e.glyph + "   " + name, detail: e.words})
		}
		list.set(lines)
	}
	return s.finder(460, "Search emoji: heart, smile, party", "Enter puts it where you were typing; it is copied too", list, find)
}

// paste presses Ctrl+V in the window in front, a moment after the keyboard went back to
// it; Ctrl+Shift+V in a terminal.
func (s *shell) paste() {
	terminal := false
	for _, w := range s.state.Windows {
		if w.Active && strings.Contains(strings.ToLower(w.App), "terminal") {
			terminal = true
		}
	}
	keys := []uint32{keyLeftCtrl}
	if terminal {
		keys = append(keys, keyLeftShift)
	}
	keys = append(keys, keyV)
	time.AfterFunc(150*time.Millisecond, func() {
		s.app.Post(func() {
			for _, k := range keys {
				s.send(talk.Order{Press: &talk.Press{Code: k, Down: true}})
			}
			for i := len(keys) - 1; i >= 0; i-- {
				s.send(talk.Order{Press: &talk.Press{Code: keys[i]}})
			}
		})
	})
}
