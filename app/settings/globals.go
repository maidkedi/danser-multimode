package settings

import "math"

var DEBUG = false
var GAME_MODE int64 = -1 // -1 = auto-detect from replay or beatmap, 0 = standard, 1 = taiko, 2 = catch, 3 = mania
var PLAY = false
var SKIP = false
var START = 0.0
var END = math.Inf(1)
var KNOCKOUT = false
var KNOCKOUTREPLAYS []string = nil
var PLAYERS = 1
var DIVIDES = 1
var SPEED = 1.0
var PITCH = 1.0
var TAG = 1
var RECORD = false
var REPLAY = ""
var LOCALOFFSET = 0
var PerfGraph = false
var CallGraph = false
var JsonPatch = ""
